package gpu

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestParseNvidia(t *testing.T) {
	out := "0, 00000000:01:00.0, NVIDIA GeForce RTX 4090, 63.80, 450.00, 45, 23378, 24564, 16\n" +
		"1, 00000000:02:00.0, Tesla T4, [N/A], [Not Supported], 40, 100, 15360, 0\n"
	got := parseNvidia(out)
	if len(got) != 2 {
		t.Fatalf("got %d cards", len(got))
	}
	a := got[0]
	if a.Card != "nvidia0" || a.PCI != "0000:01:00.0" || a.Name != "NVIDIA GeForce RTX 4090" {
		t.Errorf("names: %+v", a)
	}
	if *a.Watts != 63.8 || *a.PowerCapW != 450 || *a.TempC != 45 || *a.BusyPercent != 16 {
		t.Errorf("readings: %v %v %v %v", *a.Watts, *a.PowerCapW, *a.TempC, *a.BusyPercent)
	}
	if *a.VRAMUsed != 23378<<20 || *a.VRAMTotal != 24564<<20 || a.Integrated {
		t.Errorf("VRAM: %v of %v, integrated %v", *a.VRAMUsed, *a.VRAMTotal, a.Integrated)
	}
	if b := got[1]; b.Watts != nil || b.PowerCapW != nil || *b.TempC != 40 {
		t.Errorf("a card without power readings: %+v", b)
	}
}

// The test program stands in for nvidia-smi: it prints two cards twice, then
// runs on without printing.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_NVIDIA_SMI") != "" {
		for range 2 {
			fmt.Println("10, 00000000:02:00.0, Second, 20, 450, 40, 1, 24564, 0")
			fmt.Println("9, 00000000:01:00.0, First, 10, 450, 40, 1, 24564, 0")
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSMIStream(t *testing.T) {
	t.Setenv("FAKE_NVIDIA_SMI", "1")
	s := &Sampler{root: t.TempDir(), NvidiaSMI: os.Args[0]}
	var got []Reading
	for i := 0; len(got) < 2 && i < 200; i++ {
		got = s.Sample()
		time.Sleep(50 * time.Millisecond)
	}
	if len(got) != 2 || got[0].Name != "First" || got[1].Name != "Second" || *got[1].Watts != 20 {
		t.Fatalf("cards %+v", got)
	}
	if old := s.nvidia.latest(time.Now().Add(smiStale + time.Second)); len(old) != 0 {
		t.Errorf("readings kept after nvidia-smi went quiet: %+v", old)
	}
	s.Close()
	if got := s.Sample(); len(got) != 0 {
		t.Errorf("cards after Close: %+v", got)
	}
}
