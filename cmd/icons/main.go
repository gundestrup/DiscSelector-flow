// Command icons puts PNG pictures of the logo into the .syso files that give the
// Windows programs their icon. scripts/draw-icons.sh makes the pictures.
//
//	go run ./cmd/icons 16.png 32.png 48.png 256.png
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"log"
	"os"
)

// The machine type of each program, and its number for a relocation that is
// relative to the start of the program.
var targets = []struct {
	arch           string
	machine, reloc uint16
}{
	{"amd64", 0x8664, 3},
	{"arm64", 0xaa64, 2},
}

func main() {
	var icons [][]byte
	for _, name := range os.Args[1:] {
		b, err := os.ReadFile(name)
		if err != nil {
			log.Fatal(err)
		}
		icons = append(icons, b)
	}
	for _, t := range targets {
		b, err := syso(icons, t.machine, t.reloc)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile("rsrc_windows_"+t.arch+".syso", b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

const (
	rtIcon      = 3
	rtGroupIcon = 14
	english     = 0x409
	subdir      = 1 << 31
)

// syso is a COFF object with one section: the resources of the icons.
func syso(icons [][]byte, machine, reloc uint16) ([]byte, error) {
	if len(icons) == 0 {
		return nil, fmt.Errorf("give the PNG files of the icon")
	}
	le := binary.LittleEndian
	// The group tells Windows which sizes there are.
	group := le.AppendUint16(le.AppendUint16(le.AppendUint16(nil, 0), 1), uint16(len(icons)))
	for i, b := range icons {
		c, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || c.Width > 256 || c.Width != c.Height {
			return nil, fmt.Errorf("picture %d is not a square PNG of at most 256 pixels", i+1)
		}
		group = append(group, byte(c.Width), byte(c.Height), 0, 0) // 256 is written as 0
		group = le.AppendUint16(le.AppendUint16(group, 1), 32)
		group = le.AppendUint16(le.AppendUint32(group, uint32(len(b))), uint16(i+1))
	}
	data := append(append([][]byte{}, icons...), group)
	n := len(icons)

	// A directory is 16 bytes and 8 for each entry. They come first: the root,
	// the two types, then the language of each resource.
	dirSize := func(entries int) int { return 16 + 8*entries }
	iconDir := dirSize(2)
	groupDir := iconDir + dirSize(n)
	langDirs := groupDir + dirSize(1)
	entries := langDirs + len(data)*dirSize(1)
	start := entries + len(data)*16

	var s []byte
	dir := func(pairs ...int) {
		s = append(s, make([]byte, 12)...)
		s = le.AppendUint16(le.AppendUint16(s, 0), uint16(len(pairs)/2))
		for _, v := range pairs {
			s = le.AppendUint32(s, uint32(v))
		}
	}
	lang := func(i int) int { return langDirs + i*dirSize(1) | subdir }
	dir(rtIcon, iconDir|subdir, rtGroupIcon, groupDir|subdir)
	var ids []int
	for i := range icons {
		ids = append(ids, i+1, lang(i))
	}
	dir(ids...)
	dir(1, lang(n))
	for i := range data {
		dir(english, entries+i*16)
	}
	var relocs []byte
	at := start
	for i, b := range data {
		relocs = le.AppendUint16(le.AppendUint32(le.AppendUint32(relocs, uint32(entries+i*16)), 0), reloc)
		s = le.AppendUint32(le.AppendUint32(s, uint32(at)), uint32(len(b)))
		s = append(s, make([]byte, 8)...)
		at += (len(b) + 7) &^ 7
	}
	for _, b := range data {
		s = append(s, b...)
		s = append(s, make([]byte, (8-len(b)%8)%8)...)
	}

	const header, sectionHeader = 20, 40
	symbols := header + sectionHeader + len(s) + len(relocs)
	o := le.AppendUint16(le.AppendUint16(nil, machine), 1)
	o = le.AppendUint32(le.AppendUint32(le.AppendUint32(o, 0), uint32(symbols)), 1)
	o = le.AppendUint32(o, 0) // no optional header, no flags
	o = append(o, ".rsrc\x00\x00\x00"...)
	o = le.AppendUint32(le.AppendUint32(o, 0), 0)
	o = le.AppendUint32(le.AppendUint32(o, uint32(len(s))), header+sectionHeader)
	o = le.AppendUint32(le.AppendUint32(o, uint32(header+sectionHeader+len(s))), 0)
	o = le.AppendUint16(le.AppendUint16(o, uint16(len(data))), 0)
	o = le.AppendUint32(o, 0x40000040) // readable data
	o = append(append(o, s...), relocs...)
	o = append(o, ".rsrc\x00\x00\x00"...) // the symbol of the section
	o = le.AppendUint32(o, 0)
	o = le.AppendUint16(le.AppendUint16(o, 1), 0)
	o = append(o, 3, 0)               // static, no more records
	return le.AppendUint32(o, 4), nil // an empty string table
}
