package sys

// RawProc は1プロセス分の計測スナップショットを保持する。
// GCスキャン負荷を下げるため、ポインタを含む文字列フィールドを先頭に配置する。
type RawProc struct {
	Name       string
	LowerName  string
	PID        int32
	PPID       int32
	CreateTime int64
	Threads    uint32
	CPU        float64
	MemByte    uint64 // Private Working Set
}

type GPUAdapterStats struct {
	ID            string
	TopEngine     string
	UtilPercent   float64
	DedicatedByte uint64
	SharedByte    uint64
}

type GPUStats struct {
	Adapters      []GPUAdapterStats
	TopEngine     string
	UtilPercent   float64
	DedicatedByte uint64
	SharedByte    uint64
	Available     bool
}

type Snapshot struct {
	CorePercents    []float64
	Procs           []RawProc
	TotalCPUPercent float64
	RAMTotal        uint64
	RAMUsed         uint64
	RAMProcSum      uint64
	RAMOSShared     uint64
	GPU             GPUStats
	ProcErr         bool
}

type ProcDetail struct {
	Exe string
	Cmd string
}

type KillTarget struct {
	Label      string
	PID        int32
	CreateTime int64
}
