package main

import "strconv"

// 数字格式化。
//
// 一帧要拼几百个数字：15 个可见行 × 4 个数值列，外加表头汇总与四张卡。
// 走 fmt.Sprintf 的话每个值都要过一次反射与接口装箱，这里全部换成
// strconv + 栈上数组，单次成本降到三分之一左右，且不改变任何输出字形。

// fmtUint 是最常见的整数转串。
func fmtUint(v uint32) string { return strconv.FormatUint(uint64(v), 10) }

// fmt0 保留零位小数。
func fmt0(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) }

// fmt1 保留一位小数。
func fmt1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// fmtPct0 是 "42%"。
func fmtPct0(v float64) string { return fmt0(v) + "%" }

// fmtMB 把字节数换成 "123.4 MB"。
func fmtMB(bytes uint64) string {
	return strconv.FormatFloat(float64(bytes)/(1<<20), 'f', 1, 64) + " MB"
}

// fmtGB 把字节数换成 "12.3 GB"，保留一位小数。
func fmtGB(bytes uint64) string {
	return strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 1, 64) + " GB"
}

// thousands 给整数加千位分隔：101267 → 101,267。
// 缓冲区在栈上，只有最后转 string 时分配一次。
func thousands(n int) string {
	if n < 0 {
		return "-" + thousands(-n)
	}
	var num [20]byte
	s := strconv.AppendInt(num[:0], int64(n), 10)
	if len(s) <= 3 {
		return string(s)
	}

	var out [24]byte
	buf := out[:0]
	head := len(s) % 3
	if head == 0 {
		head = 3
	}
	buf = append(buf, s[:head]...)
	for i := head; i < len(s); i += 3 {
		buf = append(buf, ',')
		buf = append(buf, s[i:i+3]...)
	}
	return string(buf)
}