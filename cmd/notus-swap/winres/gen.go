//go:build ignore

// gen.go writes ../rsrc_windows_amd64.syso, which go build links into the
// Windows program: its icon and its manifest. Run it with go generate after
// changing app.ico or app.manifest.
//
// The .syso is a COFF object file with one section, .rsrc. Microsoft's own
// cvtres writes a symbol that Go's linker refuses, so this writes it instead.
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"
	"path/filepath"
	"slices"
)

const (
	typeIcon      = 3
	typeGroupIcon = 14
	typeManifest  = 24

	// iconID must match iconID in internal/tray.
	iconID = 1
)

type resource struct {
	kind, id uint32
	data     []byte
}

func main() {
	log.SetFlags(0)
	dir := "winres"
	manifest, err := os.ReadFile(filepath.Join(dir, "app.manifest"))
	if err != nil {
		log.Fatal(err)
	}
	ico, err := os.ReadFile(filepath.Join(dir, "app.ico"))
	if err != nil {
		log.Fatal(err)
	}
	res := append(icons(ico), resource{typeManifest, 1, manifest})
	if err := os.WriteFile("rsrc_windows_amd64.syso", object(res), 0o644); err != nil {
		log.Fatal(err)
	}
}

// icons splits an .ico file into one resource per size and the group that
// lists them. The group is the .ico's own header, with each file offset
// replaced by a resource ID.
func icons(ico []byte) []resource {
	le := binary.LittleEndian
	n := int(le.Uint16(ico[4:]))
	group := slices.Clone(ico[:6])
	var out []resource
	for i := range n {
		e := ico[6+16*i:][:16]
		size, off := le.Uint32(e[8:]), le.Uint32(e[12:])
		id := uint32(i + 1)
		out = append(out, resource{typeIcon, id, ico[off:][:size]})
		group = append(group, e[:12]...)
		group = le.AppendUint16(group, uint16(id))
	}
	return append(out, resource{typeGroupIcon, iconID, group})
}

// object builds the COFF file. res must be sorted by kind, then ID.
func object(res []resource) []byte {
	le := binary.LittleEndian
	const lang = 0x409 // US English

	var kinds []uint32
	for _, r := range res {
		if !slices.Contains(kinds, r.kind) {
			kinds = append(kinds, r.kind)
		}
	}
	// The section starts with three levels of directory (kind, ID, language),
	// then an entry for each resource, then the data.
	const dirSize, entrySize, dataEntrySize = 16, 8, 16
	idDirs := dirSize + entrySize*len(kinds)
	langDirs := idDirs + dirSize*len(kinds) + entrySize*len(res)
	entries := langDirs + (dirSize+entrySize)*len(res)
	data := entries + dataEntrySize*len(res)

	var sec bytes.Buffer
	put := func(v ...uint32) { binary.Write(&sec, le, v) }
	directory := func(n int) { put(0, 0, 0, uint32(n)<<16) } // n entries, all by ID
	const subdir = 1 << 31

	directory(len(kinds))
	at := idDirs
	for _, k := range kinds {
		put(k, uint32(at)|subdir)
		at += dirSize
		for _, r := range res {
			if r.kind == k {
				at += entrySize
			}
		}
	}
	i := 0
	for _, k := range kinds {
		n := 0
		for _, r := range res {
			if r.kind == k {
				n++
			}
		}
		directory(n)
		for range n {
			put(res[i].id, uint32(langDirs+(dirSize+entrySize)*i)|subdir)
			i++
		}
	}
	for i := range res {
		directory(1)
		put(lang, uint32(entries+dataEntrySize*i))
	}
	var relocs []uint32 // places in the section that hold an address
	at = data
	for _, r := range res {
		relocs = append(relocs, uint32(sec.Len()))
		put(uint32(at), uint32(len(r.data)), 0, 0)
		at += (len(r.data) + 7) &^ 7
	}
	for _, r := range res {
		sec.Write(r.data)
		sec.Write(make([]byte, -len(r.data)&7))
	}

	const headers = 20 + 40
	relocAt := headers + sec.Len()
	symbolAt := relocAt + 10*len(relocs)
	var out bytes.Buffer
	w := func(v any) { binary.Write(&out, le, v) }
	name := [8]byte{'.', 'r', 's', 'r', 'c'}
	// File header: x64, one section, one symbol.
	w([]uint16{0x8664, 1})
	w([]uint32{0, uint32(symbolAt), 1})
	w([]uint16{0, 0})
	// Section header: initialized data, readable.
	w(name)
	w([]uint32{0, 0, uint32(sec.Len()), headers, uint32(relocAt), 0})
	w([]uint16{uint16(len(relocs)), 0})
	w(uint32(0x40000040))
	out.Write(sec.Bytes())
	for _, r := range relocs {
		w([]uint32{r, 0})
		w(uint16(3)) // IMAGE_REL_AMD64_ADDR32NB: the address within the program
	}
	// The symbol the addresses are relative to: the start of the section.
	w(name)
	w(uint32(0))
	w([]uint16{1, 0})
	w([]uint8{3, 0})
	w(uint32(4)) // an empty string table
	return out.Bytes()
}
