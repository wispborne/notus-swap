package gpu

// The name lookups here are adapted from llama-swap's
// internal/perf/monitor/gpuname_linux.go:
//
// MIT License
//
// Copyright (c) 2024 Benson Wong
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Many AMD cards leave sysfs's product_name empty, the Radeon AI PRO R9700
// among them. Their names then come from ID lists that ship with Linux, not
// with a vendor tool. libdrm's amdgpu.ids (installed with Mesa) has AMD's
// product names by device and revision, and tells apart cards that share a
// device ID. pci.ids (hwdata) has the names lspci shows.
var (
	amdgpuIDPaths = []string{
		"/usr/share/libdrm/amdgpu.ids",
		"/opt/amdgpu/share/libdrm/amdgpu.ids",
	}
	pciIDPaths = []string{
		"/usr/share/hwdata/pci.ids",
		"/usr/share/misc/pci.ids",
		"/usr/share/pci.ids",
	}
)

// lookupName names the AMD card in dev, a sysfs device folder, from its
// device and revision IDs, or returns "".
func lookupName(dev string) string {
	id := func(f string) string {
		return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(readString(filepath.Join(dev, f)))), "0x")
	}
	device, revision := id("device"), id("revision")
	if device == "" {
		return ""
	}
	if name := amdgpuName(amdgpuIDPaths, device, revision); name != "" {
		return name
	}
	// pci.ids names such as "Navi 48 [Radeon AI PRO R9700]": the part in
	// brackets is the product.
	name := pciName(pciIDPaths, "1002", device)
	if i, j := strings.Index(name, "["), strings.LastIndex(name, "]"); i >= 0 && j > i+1 {
		name = name[i+1 : j]
	}
	if name == "" {
		return ""
	}
	return "AMD " + name
}

// amdgpuName returns the name for a device and revision, such as "7551" and
// "c0", from the first amdgpu.ids file found, or "". Like libdrm, it needs
// the revision to match.
func amdgpuName(paths []string, device, revision string) string {
	f := openFirst(paths)
	if f == nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// device_id,<tab>revision_id,<tab>product_name
		fields := strings.SplitN(sc.Text(), ",", 3)
		if len(fields) == 3 &&
			strings.EqualFold(strings.TrimSpace(fields[0]), device) &&
			strings.EqualFold(strings.TrimSpace(fields[1]), revision) {
			return strings.TrimSpace(fields[2])
		}
	}
	return ""
}

// pciName returns the pci.ids name for a vendor and device, such as "1002"
// and "7551", or "".
func pciName(paths []string, vendor, device string) string {
	f := openFirst(paths)
	if f == nil {
		return ""
	}
	defer f.Close()
	// Vendor lines are "vvvv  name", and their devices follow as "\tdddd  name".
	inVendor := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] != '\t' {
			if inVendor {
				return ""
			}
			inVendor = strings.HasPrefix(strings.ToLower(line), vendor+"  ")
			continue
		}
		if !inVendor || strings.HasPrefix(line, "\t\t") {
			continue
		}
		if id, name, ok := strings.Cut(line[1:], "  "); ok && strings.EqualFold(id, device) {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func openFirst(paths []string) *os.File {
	for _, p := range paths {
		if f, err := os.Open(p); err == nil {
			return f
		}
	}
	return nil
}
