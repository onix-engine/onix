package graphics

import (
	"errors"
	"time"
	"unsafe"

	"github.com/onix-engine/onix/render"
)

var ErrUploadUnavailable = errors.New("graphics: resource is not resident after upload")

// residentHandle caches only successful creations. A headless call leaves CPU
// geometry available for layout and does not create a residency.
func residentHandle[R render.TextureResource | render.MeshResource | render.ShaderResource](device *render.Device, values *render.DeviceValues[render.Handle[R]], create func(render.Driver) (render.Handle[R], error)) (render.Handle[R], error) {
	if handle, ok := values.Get(device); ok {
		return handle, nil
	}
	driver := device.Driver()
	if driver == nil {
		return render.Handle[R]{}, nil
	}
	handle, err := create(driver)
	if err != nil {
		return render.Handle[R]{}, err
	}
	if !handle.Valid() {
		return render.Handle[R]{}, ErrUploadUnavailable
	}
	values.Set(device, handle)
	return handle, nil
}

// UploadBudget limits work started in one Advance call. Time is checked between
// resources: a single driver call cannot be interrupted. An oversized resource
// is allowed as the first unit to guarantee progress. Non-positive Time performs
// one unit; non-positive Bytes and Resources impose no additional limit.
type UploadBudget struct {
	Time      time.Duration
	Bytes     int64
	Resources int
}

type uploadResource interface {
	uploadFor(*render.Device) error
}

type uploadHandle interface{ Valid() bool }

type uploadSource[H uploadHandle] interface {
	comparable
	RenderHandleFor(*render.Device) (H, error)
	uploadBytes() int64
}

// Keep the concrete pointer as the only field, so an interface value in the
// heterogeneous queue needs no additional allocation.
type queuedUpload[H uploadHandle, S uploadSource[H]] struct{ source S }

func (u queuedUpload[H, S]) uploadFor(device *render.Device) error {
	handle, err := u.source.RenderHandleFor(device)
	if err != nil {
		return errors.Join(ErrUploadUnavailable, err)
	}
	if !handle.Valid() {
		return ErrUploadUnavailable
	}
	return nil
}

type uploadTask struct {
	resource uploadResource
	bytes    int64
}

// UploadQueue deduplicates CPU-ready assets. All methods belong to the render
// thread, and all uploads use the explicitly supplied device.
type UploadQueue struct {
	seen   map[uploadResource]struct{}
	device *render.Device
	tasks  []uploadTask
	index  int
}

func (q *UploadQueue) add[H uploadHandle, S uploadSource[H]](value S) {
	task := queuedUpload[H, S]{source: value}
	if q.seen == nil {
		q.seen = make(map[uploadResource]struct{})
	}
	if _, ok := q.seen[task]; ok {
		return
	}
	q.seen[task] = struct{}{}
	q.tasks = append(q.tasks, uploadTask{task, value.uploadBytes()})
}

func (q *UploadQueue) AddTexture(texture *Texture) {
	if base := texture.baseTexture(); base != nil && base.usage.Has(ResourceUsageGPU) {
		q.add(base)
	}
}

func (q *UploadQueue) AddMesh(mesh *Mesh) {
	if mesh != nil {
		q.add(mesh)
	}
}

func (q *UploadQueue) AddMaterial2DShader(shader *Material2DShader) {
	if shader != nil {
		q.add(shader)
	}
}

func (q *UploadQueue) AddMeshShader(shader *MeshShader) {
	if shader != nil {
		q.add(shader)
	}
}

func (q *UploadQueue) AddMaterial3D(material Material3DData) {
	q.AddMeshShader(material.Shader)
	q.AddTexture(material.BaseColorTexture)
	q.AddTexture(material.NormalTexture)
	q.AddTexture(material.MetallicRoughnessTexture)
	for _, texture := range material.Surface.Textures() {
		q.AddTexture(texture)
	}
}

func (q *UploadQueue) Remaining() int { return len(q.tasks) - q.index }

func (q *UploadQueue) ReadyFor(device *render.Device) bool {
	return len(q.tasks) == 0 || q.device == device && q.index == len(q.tasks) && device.Driver() != nil
}

func (q *UploadQueue) Advance(device *render.Device, budget UploadBudget) (bool, error) {
	if q.device != device {
		q.device, q.index = device, 0
	}
	if len(q.tasks) == 0 {
		return true, nil
	}
	if device.Driver() == nil {
		return false, nil
	}
	if q.Remaining() == 0 {
		return true, nil
	}
	deadline := time.Now().Add(budget.Time)
	bytes, units := int64(0), 0
	for q.index < len(q.tasks) {
		task := q.tasks[q.index]
		if units > 0 && (budget.Bytes > 0 && task.bytes > budget.Bytes-bytes || budget.Resources > 0 && units >= budget.Resources || !time.Now().Before(deadline)) {
			break
		}
		if err := task.resource.uploadFor(device); err != nil {
			return false, err
		}
		q.index++
		bytes += task.bytes
		units++
	}
	return q.Remaining() == 0, nil
}

// Reset releases references and retains storage for the next preparation.
func (q *UploadQueue) Reset() {
	clear(q.tasks)
	q.tasks, q.index, q.device = q.tasks[:0], 0, nil
	clear(q.seen)
}

func (t *Texture) uploadBytes() int64 { return int64(t.payloadBytes()) }

func (m *Mesh) uploadBytes() int64 {
	return int64(len(m.Vertices))*int64(unsafe.Sizeof(render.Vertex3D{})) + int64(len(m.Indices))*4 +
		int64(len(m.Skin))*int64(unsafe.Sizeof(render.MeshSkinVertex{})) +
		int64(len(m.Vertices))*int64(len(m.MorphTargets))*int64(unsafe.Sizeof(render.MeshMorphVertex{}))
}

func (s *shaderResource[R, D]) uploadBytes() int64 { return 0 }
