package selector

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfirm(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"y 确认", "y", true},
		{"Y 确认", "Y", true},
		{"n 否认", "n", false},
		{"空回车否认", "\r", false},
		{"其他键否认", "x", false},
		{"ctrl-c 否认", "\x03", false},
		{"EOF 否认", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := Confirm(strings.NewReader(tt.input), &out, "删除模式 demo 及其 2 个技能？[y/N]")
			if err != nil || got != tt.want {
				t.Fatalf("Confirm(%q) = %v, %v, 期望 %v", tt.input, got, err, tt.want)
			}
			if !strings.Contains(out.String(), "删除模式 demo 及其 2 个技能？[y/N]") {
				t.Fatalf("输出 = %q, 期望含提示", out.String())
			}
			if !strings.HasSuffix(out.String(), "\n") {
				t.Fatalf("输出 = %q, 期望以换行收尾", out.String())
			}
		})
	}
}
