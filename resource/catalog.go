package resource

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/sha256"
)

const (
	CatalogFile    = "catalog.bin"
	CatalogVersion = 3
	BasePackage    = "base"
	ContentIDSize  = 16
)

var catalogMagic = [8]byte{'O', 'N', 'I', 'X', 'C', 'A', 'T', '3'}

// ContentID identifies identical encoded resource contents independently of
// their logical paths. It is the first 128 bits of SHA-256.
type ContentID [ContentIDSize]byte

func contentID(data []byte) ContentID {
	return digestContentID(sha256.Sum256(data))
}

func digestContentID(digest [sha256.Size]byte) ContentID {
	return ContentID(digest[:ContentIDSize])
}

type Catalog struct {
	Packages []PackageInfo
	Version  int
}

type PackageInfo struct {
	Name         string
	File         string
	URL          string
	Dependencies []string
	Assets       []AssetInfo
	Size         int64
	SHA256       [sha256.Size]byte
	Required     bool
}

// AssetInfo is the catalog-owned metadata for one logical resource. Assets in
// each package are strictly sorted by Path and line up with the package index.
type AssetInfo struct {
	Path      string
	Size      int64
	Checksum  uint32
	ContentID ContentID
}

// MarshalCatalog encodes a validated catalog into Onix's compact binary format.
func MarshalCatalog(catalog Catalog) ([]byte, error) {
	if err := catalog.Validate(); err != nil {
		return nil, err
	}
	encoder := catalogEncoder{data: append([]byte(nil), catalogMagic[:]...)}
	encoder.uvarint(uint64(catalog.Version))
	encoder.uvarint(uint64(len(catalog.Packages)))
	for _, info := range catalog.Packages {
		encoder.string(info.Name)
		encoder.string(info.File)
		encoder.string(info.URL)
		encoder.data = append(encoder.data, info.SHA256[:]...)
		encoder.uvarint(uint64(info.Size))
		encoder.bool(info.Required)
		encoder.strings(info.Dependencies)
		encoder.uvarint(uint64(len(info.Assets)))
		for _, asset := range info.Assets {
			encoder.string(asset.Path)
			encoder.uvarint(uint64(asset.Size))
			encoder.data = binary.LittleEndian.AppendUint32(encoder.data, asset.Checksum)
			encoder.data = append(encoder.data, asset.ContentID[:]...)
		}
	}
	return encoder.data, nil
}

// ParseCatalog decodes an ONIXCAT3 resource catalog.
func ParseCatalog(data []byte) (Catalog, error) {
	catalog, err := decodeCatalog(data, false)
	if err == nil {
		err = catalog.Validate()
	}
	if err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}

func decodeCatalog(data []byte, baseOnly bool) (Catalog, error) {
	if len(data) < len(catalogMagic) || !bytes.Equal(data[:len(catalogMagic)], catalogMagic[:]) {
		return Catalog{}, errors.New("resource: invalid catalog format marker")
	}
	decoder := catalogDecoder{data: data[len(catalogMagic):]}
	version, err := decoder.integer()
	if err != nil {
		return Catalog{}, errutil.Wrap("resource: decode catalog version: ", err)
	}
	count, err := decoder.length()
	if err != nil {
		return Catalog{}, errutil.Wrap("resource: decode catalog packages: ", err)
	}
	if version != CatalogVersion {
		return Catalog{}, errutil.Int("resource: unsupported catalog version ", version)
	}
	if baseOnly && count != 1 {
		return Catalog{}, errors.New("resource: expected a single base package")
	}
	catalog := Catalog{Version: version, Packages: make([]PackageInfo, count)}
	for index := range catalog.Packages {
		info := &catalog.Packages[index]
		if info.Name, err = decoder.string(); err != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Itoa(index)+" name: ", err)
		}
		if info.File, err = decoder.string(); err != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" file: ", err)
		}
		if info.URL, err = decoder.string(); err != nil {
			return Catalog{}, errutil.Wrap("resource: decode package URL: ", err)
		}
		digest, takeErr := decoder.take(sha256.Size)
		if takeErr != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" SHA-256: ", takeErr)
		}
		copy(info.SHA256[:], digest)
		size, sizeErr := decoder.uvarint()
		if sizeErr != nil || size > uint64(maxInt64) {
			if sizeErr == nil {
				sizeErr = errors.New("size overflows int64")
			}
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" size: ", sizeErr)
		}
		info.Size = int64(size)
		if info.Required, err = decoder.bool(); err != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" required flag: ", err)
		}
		if info.Dependencies, err = decoder.strings(); err != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" dependencies: ", err)
		}
		assetCount, countErr := decoder.length()
		if countErr != nil {
			return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" assets: ", countErr)
		}
		info.Assets = make([]AssetInfo, assetCount)
		for assetIndex := range info.Assets {
			asset := &info.Assets[assetIndex]
			if asset.Path, err = decoder.string(); err != nil {
				return Catalog{}, errutil.Wrap("resource: decode catalog package "+strconv.Quote(info.Name)+" asset "+strconv.Itoa(assetIndex)+" path: ", err)
			}
			assetSize, assetErr := decoder.uvarint()
			if assetErr != nil || assetSize > uint64(maxInt64) {
				if assetErr == nil {
					assetErr = errors.New("size overflows int64")
				}
				return Catalog{}, errutil.Wrap("resource: decode catalog asset "+strconv.Quote(asset.Path)+" size: ", assetErr)
			}
			asset.Size = int64(assetSize)
			checksum, checksumErr := decoder.take(4)
			if checksumErr != nil {
				return Catalog{}, errutil.Wrap("resource: decode catalog asset "+strconv.Quote(asset.Path)+" checksum: ", checksumErr)
			}
			asset.Checksum = binary.LittleEndian.Uint32(checksum)
			id, idErr := decoder.take(ContentIDSize)
			if idErr != nil {
				return Catalog{}, errutil.Wrap("resource: decode catalog asset "+strconv.Quote(asset.Path)+" content ID: ", idErr)
			}
			copy(asset.ContentID[:], id)
		}
	}
	if len(decoder.data) != 0 {
		return Catalog{}, errors.New("resource: catalog contains " + strconv.Itoa(len(decoder.data)) + " trailing bytes")
	}
	return catalog, nil
}

const maxInt64 = int64(^uint64(0) >> 1)

type catalogEncoder struct{ data []byte }

func (e *catalogEncoder) uvarint(value uint64) {
	var buffer [binary.MaxVarintLen64]byte
	length := binary.PutUvarint(buffer[:], value)
	e.data = append(e.data, buffer[:length]...)
}

func (e *catalogEncoder) string(value string) {
	e.uvarint(uint64(len(value)))
	e.data = append(e.data, value...)
}

func (e *catalogEncoder) bool(value bool) {
	if value {
		e.data = append(e.data, 1)
		return
	}
	e.data = append(e.data, 0)
}

func (e *catalogEncoder) strings(values []string) {
	e.uvarint(uint64(len(values)))
	for _, value := range values {
		e.string(value)
	}
}

type catalogDecoder struct{ data []byte }

func (d *catalogDecoder) take(size int) ([]byte, error) {
	if size < 0 || size > len(d.data) {
		return nil, errors.New("truncated data")
	}
	value := d.data[:size]
	d.data = d.data[size:]
	return value, nil
}

func (d *catalogDecoder) uvarint() (uint64, error) {
	value, length := binary.Uvarint(d.data)
	if length == 0 {
		return 0, errors.New("truncated varint")
	}
	if length < 0 {
		return 0, errors.New("varint overflow")
	}
	d.data = d.data[length:]
	return value, nil
}

func (d *catalogDecoder) integer() (int, error) {
	value, err := d.uvarint()
	if err != nil {
		return 0, err
	}
	if value > uint64(^uint(0)>>1) {
		return 0, errors.New("integer overflow")
	}
	return int(value), nil
}

func (d *catalogDecoder) length() (int, error) {
	length, err := d.integer()
	if err != nil {
		return 0, err
	}
	if length > len(d.data) {
		return 0, errors.New("collection length exceeds remaining data")
	}
	return length, nil
}

func (d *catalogDecoder) string() (string, error) {
	length, err := d.length()
	if err != nil {
		return "", err
	}
	value, err := d.take(length)
	return string(value), err
}

func (d *catalogDecoder) bool() (bool, error) {
	value, err := d.take(1)
	if err != nil {
		return false, err
	}
	if value[0] > 1 {
		return false, errors.New("invalid bool " + strconv.FormatUint(uint64(value[0]), 10))
	}
	return value[0] == 1, nil
}

func (d *catalogDecoder) strings() ([]string, error) {
	length, err := d.length()
	if err != nil {
		return nil, err
	}
	if length == 0 {
		return nil, nil
	}
	values := make([]string, length)
	for index := range values {
		if values[index], err = d.string(); err != nil {
			return nil, errutil.Wrap("item "+strconv.Itoa(index)+": ", err)
		}
	}
	return values, nil
}

func (c Catalog) indexPackageAssets(pkg int, owners map[string]assetRef) error {
	info := &c.Packages[pkg]
	previous := ""
	for i := range info.Assets {
		asset := &info.Assets[i]
		if err := validateResourcePath(asset.Path); err != nil {
			return err
		}
		if asset.Path <= previous {
			return errors.New("resource: package " + strconv.Quote(info.Name) + " assets must be sorted and unique")
		}
		previous = asset.Path
		if asset.Size < 0 {
			return errors.New("resource: asset " + strconv.Quote(asset.Path) + " has invalid size " + strconv.FormatInt(int64(asset.Size), 10))
		}
		if asset.ContentID == (ContentID{}) {
			return errors.New("resource: asset " + strconv.Quote(asset.Path) + " has an empty content ID")
		}

		if owners != nil {
			if owner, exists := owners[asset.Path]; exists {
				return errors.New("resource: file " + strconv.Quote(asset.Path) + " belongs to both " + strconv.Quote(c.Packages[owner.pkg].Name) + " and " + strconv.Quote(info.Name))
			}
			owners[asset.Path] = assetRef{pkg, i}
			continue
		}
		// In a single package, descendants can only follow a file in its sorted
		// path range. The next path may be e.g. "a.png" before "a/child".
		if i+1 < len(info.Assets) && strings.HasPrefix(info.Assets[i+1].Path, asset.Path) && assetsHavePrefix(info.Assets[i+1:], asset.Path+"/") {
			return errors.New("resource: catalog path " + strconv.Quote(asset.Path) + " is both a file and directory")
		}
	}
	return nil
}

func (c Catalog) validateBasePackage() error {
	info := &c.Packages[0]
	if info.URL != "" || info.Name != BasePackage || info.File != BasePackage+Extension || !info.Required || len(info.Dependencies) != 0 {
		return errors.New("resource: invalid single base package")
	}
	if info.Size < headerSize || info.SHA256 == ([sha256.Size]byte{}) {
		return errors.New("resource: invalid base package size or digest")
	}
	return c.indexPackageAssets(0, nil)
}

func (c Catalog) Validate() error {
	_, err := c.indexAssets()
	return err
}

// indexAssets builds the runtime lookup table while validating path ownership.
func (c Catalog) indexAssets() (map[string]assetRef, error) {
	if c.Version != CatalogVersion {
		return nil, errutil.Int("resource: unsupported catalog version ", c.Version)
	}
	if len(c.Packages) == 1 {
		return nil, c.validateBasePackage()
	}
	packages := make(map[string]PackageInfo, len(c.Packages))
	count := 0
	for i := range c.Packages {
		count += len(c.Packages[i].Assets)
	}
	owners := make(map[string]assetRef, count)
	previous := ""
	for pkg, info := range c.Packages {
		if !ValidPackageName(info.Name) {
			return nil, errutil.Quoted("resource: invalid package name ", info.Name)
		}
		if previous != "" && info.Name <= previous {
			return nil, errors.New("resource: catalog packages are not strictly sorted")
		}
		previous = info.Name
		if info.URL != "" && (info.Name == BasePackage || !ValidPackageURL(info.URL)) {
			return nil, errutil.Quoted("resource: invalid remote URL for package ", info.Name)
		}
		if info.File != info.Name+Extension {
			return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " file must be " + strconv.Quote(info.Name+Extension))
		}
		if info.Size < headerSize {
			return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " has invalid size " + strconv.FormatInt(int64(info.Size), 10))
		}
		if info.SHA256 == ([sha256.Size]byte{}) {
			return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " has an empty SHA-256")
		}
		if !strictlySorted(info.Dependencies) {
			return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " dependencies must be sorted and unique")
		}
		if err := c.indexPackageAssets(pkg, owners); err != nil {
			return nil, err
		}
		packages[info.Name] = info
	}
	base, ok := packages[BasePackage]
	if !ok || !base.Required {
		return nil, errors.New("resource: catalog requires a required " + strconv.Quote(BasePackage) + " package")
	}
	for name := range owners {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, exists := owners[parent]; exists {
				return nil, errors.New("resource: catalog path " + strconv.Quote(parent) + " is both a file and directory")
			}
		}
	}
	for _, info := range c.Packages {
		for _, dependency := range info.Dependencies {
			if dependency == info.Name {
				return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " depends on itself")
			}
			if _, ok := packages[dependency]; !ok {
				return nil, errors.New("resource: package " + strconv.Quote(info.Name) + " dependency " + strconv.Quote(dependency) + " does not exist")
			}
		}
	}
	state := make(map[string]uint8, len(packages))
	var visit func(string) error
	visit = func(name string) error {
		switch state[name] {
		case 1:
			return errutil.Quoted("resource: package dependency cycle includes ", name)
		case 2:
			return nil
		}
		state[name] = 1
		for _, dependency := range packages[name].Dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[name] = 2
		return nil
	}
	for name := range packages {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return owners, nil
}

// ValidPackageURL accepts absolute HTTP(S) addresses without embedded credentials.
func ValidPackageURL(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func ValidPackageName(name string) bool {
	if name == "" || name == "." || strings.HasSuffix(name, Extension) {
		return false
	}
	for _, char := range name {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

func strictlySorted[T cmp.Ordered](values []T) bool {
	for index := 1; index < len(values); index++ {
		if values[index] <= values[index-1] {
			return false
		}
	}
	return true
}
