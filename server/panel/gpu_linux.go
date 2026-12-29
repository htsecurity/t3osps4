package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

// From amdgpu_drm.h and the list of registers of the chip.
const (
	ioctlAMDGPUInfo = 0x40206445 // DRM_IOCTL_AMDGPU_INFO
	infoReadMMRReg  = 0x15       // AMDGPU_INFO_READ_MMR_REG
	grbmStatus      = 0x2004     // in words of 4 bytes. The kernel only gives the registers of a list, and this one is there
	everyInstance   = 0xffffffff
)

// gpuInfo is struct drm_amdgpu_info, with the part for reading a register.
type gpuInfo struct {
	answer     uint64 // address
	answerSize uint32
	query      uint32
	register   uint32
	count      uint32
	instance   uint32
	flags      uint32
}

var _ [32]byte = [unsafe.Sizeof(gpuInfo{})]byte{} // the size that the number of the request says

type gpuNode struct {
	file    int
	value   uint32
	request gpuInfo
	pinned  runtime.Pinner // the kernel writes in value, so it cannot move
}

// openGPU opens the file only for reading. It is enough for this request.
func openGPU(node string) (gpuRegister, error) {
	file, err := syscall.Open(node, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	gpu := &gpuNode{file: file}
	gpu.pinned.Pin(&gpu.value)
	gpu.request = gpuInfo{
		answer:     uint64(uintptr(unsafe.Pointer(&gpu.value))),
		answerSize: uint32(unsafe.Sizeof(gpu.value)),
		query:      infoReadMMRReg,
		register:   grbmStatus,
		count:      1,
		instance:   everyInstance,
	}
	return gpu, nil
}

func (g *gpuNode) read() (uint32, error) {
	for {
		_, _, problem := syscall.Syscall(syscall.SYS_IOCTL, uintptr(g.file), ioctlAMDGPUInfo, uintptr(unsafe.Pointer(&g.request)))
		switch problem {
		case 0:
			return g.value, nil
		case syscall.EINTR:
		default:
			return 0, problem
		}
	}
}

func (g *gpuNode) close() {
	_ = syscall.Close(g.file) // it was only read
	g.pinned.Unpin()
}
