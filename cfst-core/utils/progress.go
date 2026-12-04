package utils

import (
	"fmt"
	"sync"

	"github.com/cheggaaa/pb/v3"
)

type Bar struct {
	pb *pb.ProgressBar
}

var (
	progressHookMu sync.RWMutex
	progressHook   func(current, total int64)
)

// SetProgressHook 注册进度回调，供上层（如 cfst-web）实时获取测速进度。
// 传入 nil 可取消回调。
func SetProgressHook(fn func(current, total int64)) {
	progressHookMu.Lock()
	progressHook = fn
	progressHookMu.Unlock()
}

func getProgressHook() func(current, total int64) {
	progressHookMu.RLock()
	defer progressHookMu.RUnlock()
	return progressHook
}

func NewBar(count int, MyStrStart, MyStrEnd string) *Bar {
	tmpl := fmt.Sprintf(`{{counters . }} {{ bar . "[" "-" (cycle . "↖" "↗" "↘" "↙" ) "_" "]"}} %s {{string . "MyStr" | green}} %s `, MyStrStart, MyStrEnd)
	bar := pb.ProgressBarTemplate(tmpl).Start(count)
	return &Bar{pb: bar}
}

func (b *Bar) Grow(num int, MyStrVal string) {
	b.pb.Set("MyStr", MyStrVal).Add(num)
	if hook := getProgressHook(); hook != nil {
		hook(b.pb.Current(), b.pb.Total())
	}
}

func (b *Bar) Done() {
	b.pb.Finish()
	if hook := getProgressHook(); hook != nil {
		hook(b.pb.Total(), b.pb.Total())
	}
}
