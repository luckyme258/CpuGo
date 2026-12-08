package main

import (
	"testing"
	"time"

	"github.com/luckyme258/CpuGo/internal/collect"
)

// row 造一行测试数据。
func row(pid uint32, name string, cpu float64, ws, priv uint64, threads, handles uint32) collect.Row {
	return collect.Row{
		Process: collect.Process{
			PID: pid, Name: name, Threads: threads, Handles: handles,
			WorkingSet: ws, PrivateBytes: priv,
		},
		CPUPercent: cpu,
	}
}

func sample() []collect.Row {
	return []collect.Row{
		row(1000, "beta.exe", 1.0, 300, 200, 10, 100),
		row(2000, "Alpha.exe", 5.0, 100, 400, 30, 50),
		row(3000, "gamma.exe", 5.0, 500, 100, 20, 300),
	}
}

// names 把结果拍成名字序列，方便断言。
func names(rows []collect.Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Name
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("长度不对：got %v want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("顺序不对：got %v want %v", got, want)
		}
	}
}

func TestSortCPUDescDefault(t *testing.T) {
	a := newApp() // 默认 sortCPU + 降序
	a.apply(collect.Result{Rows: sample()})
	// CPU 都是 5.0 的两行，退到内存降序：gamma(500) 在 Alpha(100) 前
	eq(t, names(a.all), []string{"gamma.exe", "Alpha.exe", "beta.exe"})
}

func TestSortByMemory(t *testing.T) {
	a := newApp()
	a.apply(collect.Result{Rows: sample()})
	a.sortBy, a.sortDesc = sortMem, true
	a.rebuild(a.last.Rows)
	eq(t, names(a.all), []string{"gamma.exe", "beta.exe", "Alpha.exe"})
}

func TestSortByNameAscending(t *testing.T) {
	a := newApp()
	a.apply(collect.Result{Rows: sample()})
	a.sortBy, a.sortDesc = sortName, false
	a.rebuild(a.last.Rows)
	// 名称比较不区分大小写：Alpha、beta、gamma
	eq(t, names(a.all), []string{"Alpha.exe", "beta.exe", "gamma.exe"})
}

func TestSortToggleDirection(t *testing.T) {
	a := newApp()
	a.apply(collect.Result{Rows: sample()})

	// 点一次内存列：切到内存并按降序（数值列默认降序）
	a.setSort(sortMem)
	if a.sortBy != sortMem || !a.sortDesc {
		t.Fatalf("第一次点内存应为降序，got by=%v desc=%v", a.sortBy, a.sortDesc)
	}
	// 再点一次同一列：翻成升序
	a.setSort(sortMem)
	if a.sortDesc {
		t.Fatal("再点一次应翻成升序")
	}
	eq(t, names(a.all), []string{"Alpha.exe", "beta.exe", "gamma.exe"})

	// 点名称列：切过去且默认升序
	a.setSort(sortName)
	if a.sortBy != sortName || a.sortDesc {
		t.Fatalf("点名称应为升序，got by=%v desc=%v", a.sortBy, a.sortDesc)
	}
}

func TestRebuildKeepsSelectionByPID(t *testing.T) {
	a := newApp()
	a.apply(collect.Result{Rows: sample()})
	a.picked = true
	a.sel = 0 // 指向 gamma.exe

	a.sortBy, a.sortDesc = sortName, false
	a.rebuild(a.last.Rows)

	if a.sel < 0 || a.rows[a.sel].PID != 3000 {
		t.Fatalf("重排后选中应仍跟着 PID 3000，got sel=%d", a.sel)
	}
}

func TestPruneIcons(t *testing.T) {
	a := newApp()
	now := time.Now()
	a.paths[111] = pidPath{path: "C:\\old.exe", used: now.Add(-20 * time.Minute)}
	a.paths[222] = pidPath{path: "C:\\new.exe", used: now}
	a.bitmaps["C:\\old.exe"] = cachedIcon{used: now.Add(-20 * time.Minute)}
	a.bitmaps["C:\\new.exe"] = cachedIcon{used: now}

	a.pruneIcons(now)

	if _, ok := a.paths[111]; ok {
		t.Fatal("20 分钟没用的路径应被回收")
	}
	if _, ok := a.paths[222]; !ok {
		t.Fatal("刚用过的路径不该被回收")
	}
	if _, ok := a.bitmaps["C:\\old.exe"]; ok {
		t.Fatal("20 分钟没用的图标应被回收")
	}
	if _, ok := a.bitmaps["C:\\new.exe"]; !ok {
		t.Fatal("刚用过的图标不该被回收")
	}
}
