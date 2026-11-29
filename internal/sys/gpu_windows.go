//go:build windows

package sys

import (
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pdhFmtDouble = 0x00000200
	pdhMoreData  = 0x800007D2
)

var (
	modPdh                    = windows.NewLazySystemDLL("pdh.dll")
	procPdhOpenQueryW         = modPdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounterW = modPdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData   = modPdh.NewProc("PdhCollectQueryData")
	procPdhGetFmtCounterArray = modPdh.NewProc("PdhGetFormattedCounterArrayW")
	procPdhCloseQuery         = modPdh.NewProc("PdhCloseQuery")
)

type pdhFmtCounterValueDouble struct {
	CStatus uint32
	_       uint32
	Value   float64
}

type pdhFmtCounterValueItemDouble struct {
	SzName   *uint16
	FmtValue pdhFmtCounterValueDouble
}

type GPUMonitor struct {
	query     uintptr
	hUtil     uintptr
	hDedMem   uintptr
	hShareMem uintptr
	buf       []byte
}

// NewGPUMonitor は利用可能なPDHカウンタだけを個別登録する。
// 3Dだけでなく Compute（LLM推論等）・VideoDecode・Copy を含む全GPUエンジンを取得する。
func NewGPUMonitor() (*GPUMonitor, error) {
	if procPdhOpenQueryW.Find() != nil {
		return nil, syscall.EINVAL
	}
	var q uintptr
	r, _, _ := procPdhOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&q)))
	if r != 0 {
		return nil, syscall.Errno(r)
	}
	m := &GPUMonitor{query: q, buf: make([]byte, 64*1024)}

	tryAdd := func(path string) uintptr {
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return 0
		}
		var h uintptr
		rc, _, _ := procPdhAddEnglishCounterW.Call(q, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&h)))
		if rc != 0 {
			return 0
		}
		return h
	}

	m.hUtil = tryAdd(`\GPU Engine(*)\Utilization Percentage`)
	m.hDedMem = tryAdd(`\GPU Adapter Memory(*)\Dedicated Usage`)
	m.hShareMem = tryAdd(`\GPU Adapter Memory(*)\Shared Usage`)

	if m.hUtil == 0 && m.hDedMem == 0 && m.hShareMem == 0 {
		m.Close()
		return nil, nil
	}

	if rc, _, _ := procPdhCollectQueryData.Call(q); rc != 0 {
		m.Close()
		return nil, syscall.Errno(rc)
	}
	return m, nil
}

func (m *GPUMonitor) Close() {
	if m != nil && m.query != 0 {
		procPdhCloseQuery.Call(m.query)
		m.query = 0
	}
}

type adapterAccum struct {
	engines   map[string]float64
	dedicated uint64
	shared    uint64
}

// parseLUIDAndEngine は PDH インスタンス名からアダプタLUIDとエンジン種別を抽出する。
// 例: pid_1234_luid_0x00000000_0x0000F123_phys_0_eng_0_engtype_Compute_0
func parseLUIDAndEngine(inst string) (adapterID, engType string) {
	adapterID = "default"
	if idx := strings.Index(inst, "luid_"); idx >= 0 {
		rest := inst[idx+5:]
		// luid_0xHIGH_0xLOW の2セグメントをアダプタIDとして切り出す
		parts := strings.SplitN(rest, "_", 3)
		if len(parts) >= 2 {
			adapterID = parts[0] + "_" + parts[1]
		} else if len(parts) == 1 && parts[0] != "" {
			adapterID = parts[0]
		}
	}
	if idx := strings.Index(inst, "engtype_"); idx >= 0 {
		engType = inst[idx+8:]
	}
	return adapterID, engType
}

func (m *GPUMonitor) Sample() GPUStats {
	if m == nil || m.query == 0 {
		return GPUStats{Available: false}
	}
	if r, _, _ := procPdhCollectQueryData.Call(m.query); r != 0 {
		return GPUStats{Available: false}
	}

	adapters := make(map[string]*adapterAccum, 4)
	getOrCreate := func(id string) *adapterAccum {
		a, ok := adapters[id]
		if !ok {
			a = &adapterAccum{engines: make(map[string]float64, 8)}
			adapters[id] = a
		}
		return a
	}

	if m.hUtil != 0 {
		m.forEachCounterItem(m.hUtil, func(name string, val float64) {
			if val <= 0 {
				return
			}
			luid, eng := parseLUIDAndEngine(name)
			if eng == "" {
				eng = "Other"
			}
			getOrCreate(luid).engines[eng] += val
		})
	}
	if m.hDedMem != 0 {
		m.forEachCounterItem(m.hDedMem, func(name string, val float64) {
			if val <= 0 {
				return
			}
			luid, _ := parseLUIDAndEngine(name)
			getOrCreate(luid).dedicated += uint64(val)
		})
	}
	if m.hShareMem != 0 {
		m.forEachCounterItem(m.hShareMem, func(name string, val float64) {
			if val <= 0 {
				return
			}
			luid, _ := parseLUIDAndEngine(name)
			getOrCreate(luid).shared += uint64(val)
		})
	}

	keys := make([]string, 0, len(adapters))
	for k := range adapters {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := GPUStats{
		Available: true,
		Adapters:  make([]GPUAdapterStats, 0, len(keys)),
	}
	for _, k := range keys {
		a := adapters[k]
		var maxUtil float64
		var topEng string
		for eng, sum := range a.engines {
			if sum > 100 {
				sum = 100
			}
			if sum > maxUtil {
				maxUtil = sum
				topEng = eng
			}
		}
		out.Adapters = append(out.Adapters, GPUAdapterStats{
			ID:            k,
			TopEngine:     topEng,
			UtilPercent:   maxUtil,
			DedicatedByte: a.dedicated,
			SharedByte:    a.shared,
		})
		if maxUtil > out.UtilPercent {
			out.UtilPercent = maxUtil
			out.TopEngine = topEng
		}
		out.DedicatedByte += a.dedicated
		out.SharedByte += a.shared
	}
	return out
}

func (m *GPUMonitor) forEachCounterItem(hCounter uintptr, fn func(name string, val float64)) {
	bufSize := uint32(len(m.buf))
	var itemCount uint32

	r, _, _ := procPdhGetFmtCounterArray.Call(
		hCounter, pdhFmtDouble,
		uintptr(unsafe.Pointer(&bufSize)),
		uintptr(unsafe.Pointer(&itemCount)),
		uintptr(unsafe.Pointer(&m.buf[0])),
	)
	if r == pdhMoreData {
		bufSize = 0
		itemCount = 0
		r2, _, _ := procPdhGetFmtCounterArray.Call(
			hCounter, pdhFmtDouble,
			uintptr(unsafe.Pointer(&bufSize)),
			uintptr(unsafe.Pointer(&itemCount)),
			0,
		)
		if r2 != pdhMoreData || bufSize == 0 {
			return
		}
		if int(bufSize) > cap(m.buf) {
			m.buf = make([]byte, bufSize+4096)
		} else {
			m.buf = m.buf[:bufSize]
		}
		r, _, _ = procPdhGetFmtCounterArray.Call(
			hCounter, pdhFmtDouble,
			uintptr(unsafe.Pointer(&bufSize)),
			uintptr(unsafe.Pointer(&itemCount)),
			uintptr(unsafe.Pointer(&m.buf[0])),
		)
	}
	if r != 0 || itemCount == 0 {
		return
	}
	items := unsafe.Slice((*pdhFmtCounterValueItemDouble)(unsafe.Pointer(&m.buf[0])), itemCount)
	for _, it := range items {
		if it.FmtValue.CStatus != 0 {
			continue
		}
		name := ""
		if it.SzName != nil {
			name = windows.UTF16PtrToString(it.SzName)
		}
		fn(name, it.FmtValue.Value)
	}
}
