//go:build windows && (amd64 || arm64)

package sys

import (
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	sysProcessInformationClass              = 5
	sysProcessorPerformanceInformationClass = 8
	procCommandLineInformationClass         = 60
	statusInfoLengthMismatch                = 0xC0000004
)

var (
	modNtdll                        = windows.NewLazySystemDLL("ntdll.dll")
	procNtQuerySystemInformation    = modNtdll.NewProc("NtQuerySystemInformation")
	procNtQuerySystemInformationEx  = modNtdll.NewProc("NtQuerySystemInformationEx")
	procNtQueryInformationProcess   = modNtdll.NewProc("NtQueryInformationProcess")

	modKernel32                      = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx         = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetActiveProcessorGroupCount = modKernel32.NewProc("GetActiveProcessorGroupCount")
	procGetActiveProcessorCount      = modKernel32.NewProc("GetActiveProcessorCount")
)

// windows/amd64・arm64 の SYSTEM_PROCESS_INFORMATION (先頭 0x98 bytes)
type sysProcessInfo struct {
	NextEntryOffset              uint32  // 0x00
	NumberOfThreads              uint32  // 0x04
	WorkingSetPrivateSize        int64   // 0x08 (Private Working Set)
	HardFaultCount               uint32  // 0x10
	NumberOfThreadsHighWatermark uint32  // 0x14
	CycleTime                    uint64  // 0x18
	CreateTime                   int64   // 0x20
	UserTime                     int64   // 0x28 (100ns単位)
	KernelTime                   int64   // 0x30 (100ns単位)
	ImageNameLength              uint16  // 0x38
	ImageNameMaximumLength       uint16  // 0x3A
	_                            uint32  // 0x3C
	ImageNameBuffer              *uint16 // 0x40
	BasePriority                 int32   // 0x48
	_                            uint32  // 0x4C
	UniqueProcessId              uintptr // 0x50
	InheritedFromUniqueProcessId uintptr // 0x58
	HandleCount                  uint32  // 0x60
	SessionId                    uint32  // 0x64
	UniqueProcessKey             uintptr // 0x68
	PeakVirtualSize              uintptr // 0x70
	VirtualSize                  uintptr // 0x78
	PageFaultCount               uint32  // 0x80
	_                            uint32  // 0x84
	PeakWorkingSetSize           uintptr // 0x88
	WorkingSetSize               uintptr // 0x90
}

// SYSTEM_PROCESSOR_PERFORMANCE_INFORMATION (48 bytes)
// KernelTime は IdleTime を含むため、稼働時間は (KernelTime - IdleTime) + UserTime で計算する。
type sysProcPerfInfo struct {
	IdleTime   int64
	KernelTime int64
	UserTime   int64
	Reserved1  [2]int64
	Reserved2  uint32
	_          uint32
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	_             uint32
	Buffer        *uint16
}

type procKey struct {
	pid        int32
	createTime int64
}

type cachedName struct {
	name  string
	lower string
}

type prevCPUState struct {
	createTime int64
	totalTicks int64
	emaPct     float64
}

type Collector struct {
	gpu        *GPUMonitor
	ntBuf      []byte
	procsBuf   []RawProc
	perfBuf    []sysProcPerfInfo
	prevPerf   []sysProcPerfInfo
	coresBuf   []float64
	prevCPU    map[int32]prevCPUState
	alivePIDs  map[int32]struct{}
	aliveKeys  map[procKey]struct{}
	nameCache  map[procKey]cachedName
	lastSample time.Time
	numCPU     int

	detailMu    sync.Mutex
	detailCache map[procKey]ProcDetail
}

func NewCollector() *Collector {
	gpu, _ := NewGPUMonitor()
	numCPU := max(1, runtime.NumCPU())
	c := &Collector{
		gpu:         gpu,
		ntBuf:       make([]byte, 512*1024),
		procsBuf:    make([]RawProc, 0, 512),
		perfBuf:     make([]sysProcPerfInfo, 0, numCPU),
		prevPerf:    make([]sysProcPerfInfo, 0, numCPU),
		coresBuf:    make([]float64, 0, numCPU),
		prevCPU:     make(map[int32]prevCPUState, 512),
		alivePIDs:   make(map[int32]struct{}, 512),
		aliveKeys:   make(map[procKey]struct{}, 512),
		nameCache:   make(map[procKey]cachedName, 512),
		lastSample:  time.Now(),
		numCPU:      numCPU,
		detailCache: make(map[procKey]ProcDetail, 128),
	}
	// 初回ベースライン取得
	_, _ = c.queryPerCoreCPU()
	_, _ = c.queryNTProcesses(time.Second, true)
	c.lastSample = time.Now()
	return c
}

func (c *Collector) Close() {
	if c.gpu != nil {
		c.gpu.Close()
	}
}

func (c *Collector) Collect() Snapshot {
	now := time.Now()
	dt := now.Sub(c.lastSample)
	c.lastSample = now
	// 一時停止やスリープ復帰などで大きく間隔が空いた場合はベースライン再同期のみ
	resetBaseline := dt <= 0 || dt > 10*time.Second
	if dt <= 0 {
		dt = time.Second
	}

	cores, totalCPU := c.queryPerCoreCPU()
	ramTotal, ramUsed := queryMemory()

	procs, err := c.queryNTProcesses(dt, resetBaseline)
	procErr := err != nil
	if procErr {
		procs = nil
	}

	var procMemSum uint64
	for i := range procs {
		procMemSum += procs[i].MemByte
	}

	var osShared uint64
	if ramUsed > procMemSum {
		osShared = ramUsed - procMemSum
	}

	// スナップショット用に軽量コピーを返す（UI側とスライス競合させない）
	procsOut := make([]RawProc, len(procs))
	copy(procsOut, procs)
	coresOut := make([]float64, len(cores))
	copy(coresOut, cores)

	return Snapshot{
		CorePercents:    coresOut,
		TotalCPUPercent: totalCPU,
		RAMTotal:        ramTotal,
		RAMUsed:         ramUsed,
		RAMProcSum:      procMemSum,
		RAMOSShared:     osShared,
		GPU:             c.gpu.Sample(),
		Procs:           procsOut,
		ProcErr:         procErr,
	}
}

func queryMemory() (total, used uint64) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 {
		return 0, 0
	}
	if ms.TotalPhys >= ms.AvailPhys {
		return ms.TotalPhys, ms.TotalPhys - ms.AvailPhys
	}
	return ms.TotalPhys, 0
}

// NtQuerySystemInformation(Ex) でコア別CPU使用率をゼロアロケーション取得
func (c *Collector) queryPerCoreCPU() ([]float64, float64) {
	c.perfBuf = c.perfBuf[:0]

	groups := uint16(1)
	if procGetActiveProcessorGroupCount.Find() == nil {
		if g, _, _ := procGetActiveProcessorGroupCount.Call(); g > 1 {
			groups = uint16(g)
		}
	}

	if groups > 1 && procNtQuerySystemInformationEx.Find() == nil && procGetActiveProcessorCount.Find() == nil {
		for grp := uint16(0); grp < groups; grp++ {
			cnt, _, _ := procGetActiveProcessorCount.Call(uintptr(grp))
			if cnt == 0 {
				continue
			}
			tmp := make([]sysProcPerfInfo, cnt)
			var retLen uint32
			r, _, _ := procNtQuerySystemInformationEx.Call(
				sysProcessorPerformanceInformationClass,
				uintptr(unsafe.Pointer(&grp)),
				unsafe.Sizeof(grp),
				uintptr(unsafe.Pointer(&tmp[0])),
				uintptr(len(tmp))*unsafe.Sizeof(sysProcPerfInfo{}),
				uintptr(unsafe.Pointer(&retLen)),
			)
			if r == 0 {
				n := int(retLen / uint32(unsafe.Sizeof(sysProcPerfInfo{})))
				c.perfBuf = append(c.perfBuf, tmp[:min(n, len(tmp))]...)
			}
		}
	} else {
		need := max(c.numCPU, 1)
		if cap(c.perfBuf) < need {
			c.perfBuf = make([]sysProcPerfInfo, need)
		} else {
			c.perfBuf = c.perfBuf[:need]
		}
		var retLen uint32
		r, _, _ := procNtQuerySystemInformation.Call(
			sysProcessorPerformanceInformationClass,
			uintptr(unsafe.Pointer(&c.perfBuf[0])),
			uintptr(len(c.perfBuf))*unsafe.Sizeof(sysProcPerfInfo{}),
			uintptr(unsafe.Pointer(&retLen)),
		)
		if r != 0 {
			return c.coresBuf[:0], 0
		}
		n := int(retLen / uint32(unsafe.Sizeof(sysProcPerfInfo{})))
		c.perfBuf = c.perfBuf[:min(n, len(c.perfBuf))]
	}

	n := len(c.perfBuf)
	if n == 0 {
		return c.coresBuf[:0], 0
	}
	if cap(c.coresBuf) < n {
		c.coresBuf = make([]float64, n)
	} else {
		c.coresBuf = c.coresBuf[:n]
	}

	var totalPct float64
	if len(c.prevPerf) == n {
		var sumActive, sumTotal int64
		for i := 0; i < n; i++ {
			curr := c.perfBuf[i]
			prev := c.prevPerf[i]
			idleDelta := curr.IdleTime - prev.IdleTime
			kernelDelta := curr.KernelTime - prev.KernelTime
			userDelta := curr.UserTime - prev.UserTime
			activeDelta := (kernelDelta - idleDelta) + userDelta
			totalDelta := kernelDelta + userDelta
			pct := 0.0
			if totalDelta > 0 && activeDelta > 0 {
				pct = float64(activeDelta) / float64(totalDelta) * 100.0
				if pct > 100 {
					pct = 100
				}
			}
			c.coresBuf[i] = pct
			if totalDelta > 0 && activeDelta > 0 {
				sumActive += activeDelta
				sumTotal += totalDelta
			}
		}
		if sumTotal > 0 {
			totalPct = float64(sumActive) / float64(sumTotal) * 100.0
			if totalPct > 100 {
				totalPct = 100
			}
		}
	} else {
		for i := 0; i < n; i++ {
			c.coresBuf[i] = 0
		}
	}

	if cap(c.prevPerf) < n {
		c.prevPerf = make([]sysProcPerfInfo, n)
	} else {
		c.prevPerf = c.prevPerf[:n]
	}
	copy(c.prevPerf, c.perfBuf)
	return c.coresBuf, totalPct
}

// NtQuerySystemInformation 1回の呼び出しで全プロセスを一括取得
func (c *Collector) queryNTProcesses(dt time.Duration, resetBaseline bool) ([]RawProc, error) {
	var (
		retLen uint32
		lastR  uintptr
	)
	for attempt := 0; attempt < 6; attempt++ {
		lastR, _, _ = procNtQuerySystemInformation.Call(
			sysProcessInformationClass,
			uintptr(unsafe.Pointer(&c.ntBuf[0])),
			uintptr(len(c.ntBuf)),
			uintptr(unsafe.Pointer(&retLen)),
		)
		if lastR == 0 {
			break
		}
		if uint32(lastR) == statusInfoLengthMismatch {
			newSize := max(int(retLen)+64*1024, len(c.ntBuf)*2)
			c.ntBuf = make([]byte, newSize)
			continue
		}
		return nil, syscall.Errno(lastR)
	}
	if lastR != 0 {
		return nil, syscall.Errno(lastR)
	}

	clear(c.alivePIDs)
	clear(c.aliveKeys)
	c.procsBuf = c.procsBuf[:0]
	denomSec := dt.Seconds() * float64(c.numCPU)
	offset := uintptr(0)

	for {
		if offset+unsafe.Sizeof(sysProcessInfo{}) > uintptr(len(c.ntBuf)) {
			break
		}
		info := (*sysProcessInfo)(unsafe.Pointer(&c.ntBuf[offset]))
		pid := int32(info.UniqueProcessId)

		if pid > 0 {
			c.alivePIDs[pid] = struct{}{}
			key := procKey{pid: pid, createTime: info.CreateTime}
			c.aliveKeys[key] = struct{}{}

			cn, ok := c.nameCache[key]
			if !ok {
				name := "System"
				if info.ImageNameLength > 0 && info.ImageNameBuffer != nil {
					u16 := unsafe.Slice(info.ImageNameBuffer, info.ImageNameLength/2)
					name = windows.UTF16ToString(u16)
				}
				cn = cachedName{name: name, lower: strings.ToLower(name)}
				c.nameCache[key] = cn
			}

			totalTicks := info.KernelTime + info.UserTime
			var cpuPct float64
			if !resetBaseline {
				if prev, ok := c.prevCPU[pid]; ok && prev.createTime == info.CreateTime {
					deltaTicks := totalTicks - prev.totalTicks
					if deltaTicks > 0 && denomSec > 0 {
						raw := (float64(deltaTicks) / 1e7) / denomSec * 100.0
						if raw > 100 {
							raw = 100
						}
						cpuPct = 0.7*raw + 0.3*prev.emaPct
					} else {
						cpuPct = 0.3 * prev.emaPct
					}
				}
			}
			if cpuPct < 0.1 {
				cpuPct = 0
			}
			c.prevCPU[pid] = prevCPUState{
				createTime: info.CreateTime,
				totalTicks: totalTicks,
				emaPct:     cpuPct,
			}

			var memBytes uint64
			if info.WorkingSetPrivateSize > 0 {
				memBytes = uint64(info.WorkingSetPrivateSize)
			} else if info.WorkingSetSize > 0 {
				memBytes = uint64(info.WorkingSetSize)
			}

			c.procsBuf = append(c.procsBuf, RawProc{
				Name:       cn.name,
				LowerName:  cn.lower,
				PID:        pid,
				PPID:       int32(info.InheritedFromUniqueProcessId),
				CreateTime: info.CreateTime,
				Threads:    info.NumberOfThreads,
				CPU:        cpuPct,
				MemByte:    memBytes,
			})
		}

		if info.NextEntryOffset == 0 {
			break
		}
		offset += uintptr(info.NextEntryOffset)
	}

	for pid := range c.prevCPU {
		if _, ok := c.alivePIDs[pid]; !ok {
			delete(c.prevCPU, pid)
		}
	}
	for k := range c.nameCache {
		if _, ok := c.aliveKeys[k]; !ok {
			delete(c.nameCache, k)
		}
	}
	return c.procsBuf, nil
}

// 選択中プロセスだけオンデマンド取得＋スレッドセーフキャッシュ
// PROCESS_QUERY_LIMITED_INFORMATION のみで EXEパスとコマンドラインを取得する。
func (c *Collector) GetDetail(pid int32, createTime int64) ProcDetail {
	key := procKey{pid: pid, createTime: createTime}

	c.detailMu.Lock()
	if d, ok := c.detailCache[key]; ok {
		c.detailMu.Unlock()
		return d
	}
	c.detailMu.Unlock()

	d := ProcDetail{Exe: "-", Cmd: "-"}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err == nil {
		defer windows.CloseHandle(h)
		if exe := queryExePath(h); exe != "" {
			d.Exe = exe
		}
		if cmd := queryCommandLine(h); cmd != "" {
			d.Cmd = cmd
		}
	}

	c.detailMu.Lock()
	if len(c.detailCache) > 512 {
		clear(c.detailCache)
	}
	c.detailCache[key] = d
	c.detailMu.Unlock()
	return d
}

func queryExePath(h windows.Handle) string {
	buf := make([]uint16, windows.MAX_PATH)
	for attempt := 0; attempt < 4; attempt++ {
		size := uint32(len(buf))
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size])
		}
		if err == windows.ERROR_INSUFFICIENT_BUFFER {
			buf = make([]uint16, len(buf)*2)
			continue
		}
		return ""
	}
	return ""
}

func queryCommandLine(h windows.Handle) string {
	if procNtQueryInformationProcess.Find() != nil {
		return ""
	}
	buf := make([]byte, 1024)
	for attempt := 0; attempt < 4; attempt++ {
		var retLen uint32
		r, _, _ := procNtQueryInformationProcess.Call(
			uintptr(h),
			procCommandLineInformationClass,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&retLen)),
		)
		if r == 0 {
			us := (*unicodeString)(unsafe.Pointer(&buf[0]))
			if us.Length == 0 || us.Buffer == nil {
				return ""
			}
			u16 := unsafe.Slice(us.Buffer, us.Length/2)
			return windows.UTF16ToString(u16)
		}
		if int(retLen) > len(buf) && retLen <= 1<<20 {
			buf = make([]byte, retLen+64)
			continue
		}
		return ""
	}
	return ""
}
