package main

import (
	"bytes"
	"debug/pe"
	"image"
	"image/png"
	"testing"
)

func TestSyso(t *testing.T) {
	var icon bytes.Buffer
	if err := png.Encode(&icon, image.NewNRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		b, err := syso([][]byte{icon.Bytes()}, target.machine, target.reloc)
		if err != nil {
			t.Fatal(err)
		}
		f, err := pe.NewFile(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		s := f.Section(".rsrc")
		if s == nil || len(s.Relocs) != 2 {
			t.Fatalf("%s: unexpected section %+v", target.arch, s)
		}
		data, err := s.Data()
		if err != nil || !bytes.Contains(data, icon.Bytes()) {
			t.Errorf("%s: the picture is not in it: %v", target.arch, err)
		}
	}
	if _, err := syso([][]byte{[]byte("no picture")}, 0x8664, 3); err == nil {
		t.Error("accepted what is not a PNG")
	}
}
