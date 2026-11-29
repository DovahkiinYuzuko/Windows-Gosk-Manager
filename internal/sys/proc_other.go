//go:build !windows || (!amd64 && !arm64)

package sys

type Collector struct{}

func NewCollector() *Collector                { return &Collector{} }
func (c *Collector) Close()                   {}
func (c *Collector) Collect() Snapshot        { return Snapshot{} }
func (c *Collector) GetDetail(int32, int64) ProcDetail {
	return ProcDetail{Exe: "-", Cmd: "-"}
}
