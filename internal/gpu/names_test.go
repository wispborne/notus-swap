package gpu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLookupName(t *testing.T) {
	dir := t.TempDir()
	amd := filepath.Join(dir, "amdgpu.ids")
	pci := filepath.Join(dir, "pci.ids")
	os.WriteFile(amd, []byte("# comment\n1.0.0\n7550,\tC0,\tAMD Radeon RX 9070 XT\n7551,\tC0,\tAMD Radeon AI PRO R9700\n"), 0o644)
	os.WriteFile(pci, []byte("# comment\n1000  Broadcom\n\t7551  Not this one\n1002  Advanced Micro Devices, Inc. [AMD/ATI]\n\t744c  Navi 31 [Radeon RX 7900 XT/7900 XTX/7900 GRE/7900M]\n\t\t1002 0e3b  Some subsystem\n\t7551  Navi 48 [Radeon AI PRO R9700]\n\t7552  Navi 48\n10de  NVIDIA Corporation\n"), 0o644)
	defer func(a, p []string) { amdgpuIDPaths, pciIDPaths = a, p }(amdgpuIDPaths, pciIDPaths)
	amdgpuIDPaths, pciIDPaths = []string{filepath.Join(dir, "missing"), amd}, []string{pci}

	cases := []struct{ device, revision, want string }{
		{"0x7551", "0xc0", "AMD Radeon AI PRO R9700"},                       // amdgpu.ids
		{"0x7551", "0xc1", "AMD Radeon AI PRO R9700"},                       // revision unknown: pci.ids, in brackets
		{"0x744c", "0xc8", "AMD Radeon RX 7900 XT/7900 XTX/7900 GRE/7900M"}, // pci.ids only
		{"0x7552", "0xc0", "AMD Navi 48"},                                   // no brackets
		{"0x9999", "0xc0", ""},
	}
	for _, c := range cases {
		dev := t.TempDir()
		os.WriteFile(filepath.Join(dev, "device"), []byte(c.device+"\n"), 0o644)
		os.WriteFile(filepath.Join(dev, "revision"), []byte(c.revision+"\n"), 0o644)
		if got := lookupName(dev); got != c.want {
			t.Errorf("%s %s: got %q, want %q", c.device, c.revision, got, c.want)
		}
	}

	// The sampler uses it for a card with no product_name, and keeps it.
	root := t.TempDir()
	fakeCard(t, root, "card1", "0000:03:00.0", map[string]string{"device": "0x7551\n", "revision": "0xc0\n"})
	s := NewSampler(root)
	if rs := s.Sample(); len(rs) != 1 || rs[0].Name != "AMD Radeon AI PRO R9700" {
		t.Fatalf("got %+v", rs)
	}
}
