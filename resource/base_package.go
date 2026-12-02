package resource

import "path/filepath"

// OpenBasePackage mounts a catalog containing only the required base package.
// Generated single-package applications can link this entry independently of
// the dependency loader. Close releases the backing file after all blobs close.
func OpenBasePackage(directory string) (*Reader, error) {
	data, err := readCatalogFile(directory)
	if err != nil {
		return nil, err
	}
	catalog, err := parseBaseCatalog(data)
	if err != nil {
		return nil, err
	}
	source, err := openPackageFile(filepath.Join(directory, BasePackage+Extension))
	if err != nil {
		return nil, err
	}
	return openPackageReader(catalog.Packages[0], source)
}

// NewMemoryBasePackage takes ownership of the base package bytes.
func NewMemoryBasePackage(catalogData, data []byte) (*Reader, error) {
	catalog, err := parseBaseCatalog(catalogData)
	if err != nil {
		return nil, err
	}
	return openPackageReader(catalog.Packages[0], PackageSource{ReaderAt: newMemorySource(data), Size: int64(len(data))})
}

func parseBaseCatalog(data []byte) (Catalog, error) {
	catalog, err := decodeCatalog(data, true)
	if err != nil {
		return Catalog{}, err
	}
	if err := catalog.validateBasePackage(); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}
