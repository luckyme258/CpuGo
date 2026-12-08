// cpugo-probe 是采集层的命令行探针：连续采两轮，打印 CPU/内存与 Top 进程。
//
// 用途：验证数据口径与耗时，不参与最终发布。
package main

import (
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/luckyme258/CpuGo/internal/collect"
)

func main() {
	interval := 5 * time.Second
	if len(os.Args) > 1 {
		if d, err := time.ParseDuration(os.Args[1]); err == nil {
			interval = d
		}
	}

	s := collect.NewSampler()
	fmt.Printf("管理员权限: %v\n", collect.IsAdmin())

	if _, err := s.Sample(); err != nil {
		fmt.Println("基准采样失败:", err)
		return
	}
	fmt.Printf("基准已建立，等待 %s 取第二帧…\n", interval)
	time.Sleep(interval)

	t0 := time.Now()
	res, err := s.Sample()
	cost := time.Since(t0)
	if err != nil {
		fmt.Println("采样失败:", err)
		return
	}

	fmt.Printf("采样耗时: %v  进程数: %d  间隔: %v\n", cost, len(res.Rows), res.Interval.Round(time.Millisecond))
	fmt.Printf("整机 CPU: %.1f%%   内存: %.1f%%  (%.1f/%.1f GB)\n",
		res.CPU, res.Memory.LoadPct,
		float64(res.Memory.TotalPhys-res.Memory.AvailPhys)/(1<<30),
		float64(res.Memory.TotalPhys)/(1<<30))
	if res.DiskOK {
		fmt.Printf("磁盘: 读 %.2f MB/s  写 %.2f MB/s\n", res.DiskRead/(1<<20), res.DiskWrite/(1<<20))
	} else {
		fmt.Println("磁盘: 计数器不可用")
	}
	if res.NetOK {
		fmt.Printf("网络: 合计 %.3f MB/s\n", res.Net/(1<<20))
	} else {
		fmt.Println("网络: 计数器不可用")
	}

	sort.Slice(res.Rows, func(i, j int) bool { return res.Rows[i].CPUPercent > res.Rows[j].CPUPercent })
	fmt.Printf("\n%-7s %-28s %7s %8s %9s %6s\n", "PID", "名称", "CPU%", "内存MB", "私有MB", "线程")
	for i, r := range res.Rows {
		if i >= 15 {
			break
		}
		name := r.Name
		if name == "" {
			name = "(System Idle / 无名)"
		}
		if len(name) > 26 {
			name = name[:26]
		}
		fmt.Printf("%-7d %-28s %7.1f %8.1f %9.1f %6d\n",
			r.PID, name, r.CPUPercent,
			float64(r.WorkingSet)/(1<<20),
			float64(r.PrivateBytes)/(1<<20),
			r.Threads)
	}
}
