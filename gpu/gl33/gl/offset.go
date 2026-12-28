package gl

// #include <stdint.h>
// #ifdef _WIN32
// #include <windows.h>
// #endif
// #ifndef APIENTRY
// #define APIENTRY
// #endif
// typedef void (APIENTRY *GPDRAWELEMENTSINSTANCED)(uint32_t, int32_t, uint32_t, const void *, int32_t);
// static void drawElementsAt(GPDRAWELEMENTSINSTANCED fn, uint32_t mode, int32_t count, uint32_t type, uintptr_t offset, int32_t instances) {
//     fn(mode, count, type, (const void *)offset, instances);
// }
import "C"

// DrawElementsInstancedWithOffset keeps element-buffer offsets out of Go's pointer space.
func DrawElementsInstancedWithOffset(mode uint32, count int32, typ uint32, offset uintptr, instances int32) {
	C.drawElementsAt(gpDrawElementsInstanced, C.uint32_t(mode), C.int32_t(count), C.uint32_t(typ), C.uintptr_t(offset), C.int32_t(instances))
}
