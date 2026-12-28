package input

import (
	"math"
	"testing"
)

func TestRecordPrivateControls(t *testing.T) {
	var s State
	s.ApplyText([]byte("secret"))
	if _, err := s.Recording(); err == nil {
		t.Fatal("text input stored")
	}
	s.BeginFrame()
	s.ApplyKeyDown(KeyW, 0, ModCtrl, false)
	s.ApplyPadAdded(42910, "private name")
	s.ApplyPadButton(42910, PadA, true)
	s.ApplyPadAxis(42910, PadLeftX, -.5)
	r, err := s.Recording()
	if err != nil {
		t.Fatal(err)
	}
	q, err := r.Input()
	if err != nil || !q.KeyPressed(KeyW) || !q.PadPressed(0, PadA) || q.PadName(0) != "" || q.PadIdentity(0) == 42910 || q.PadAxisValue(0, PadLeftX) != -.5 || q.PadPressOrder(0, PadA) != s.PadPressOrder(0, PadA) || len(q.Text()) != 0 {
		t.Fatal("controls or privacy", err)
	}
	if again, err := q.Recording(); err != nil || again != r {
		t.Fatal(err)
	}
	r.MousePos.X = float32(math.NaN())
	if _, err := r.Input(); err == nil {
		t.Fatal("nonfinite position")
	}
}
