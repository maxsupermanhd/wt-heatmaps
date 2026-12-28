package wt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/maxsupermanhd/oodle-go"
	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
)

const (
	tankMapPack   = "content/base/res/locations_maps.dxp.bin"
	tankMapPackHQ = "content.hq/hq_tex/res/hq_tex_locations_maps.dxp.bin"
)

type TankMap struct {
	Pack          string
	Offset        int64
	Size          int
	Format        string
	Flags         uint32
	Width, Height int
	Levels        int
	MemSize       int
}

func newTankMaps(l *wtcontent.GameFilesLoader, files wtcontent.GameFilesProvider, levels map[string]LevelCoords) (ret map[string]TankMap, unsure []string, missing []error, err error) {
	packs := map[string]map[string]TankMap{}
	for _, pack := range []string{tankMapPack, tankMapPackHQ} {
		p, err := readTexturePack(l, files, pack)
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, err)
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		packs[pack] = p
	}
	base, hasBase := packs[tankMapPack]
	hq, hasHQ := packs[tankMapPackHQ]
	ret = map[string]TankMap{}
	for level := range levels {
		name := strings.TrimSuffix(strings.TrimPrefix(level, "levels/"), ".bin")
		blk, err := l.Blk("aces.vromfs.bin", "levels/"+name+".blk")
		if err != nil {
			return nil, nil, nil, err
		}
		tex := name + "_tankmap"
		if v, ok := blk["customLevelTankMap"].(string); ok {
			tex = strings.TrimSuffix(v, "*")
		}
		t, ok := hq[tex+"$hq"]
		if !ok && (!hasHQ || !hasBase) {
			unsure = append(unsure, level)
			continue
		}
		if !ok {
			t, ok = base[tex]
		}
		if !ok {
			continue
		}
		if (t.Format != "DXT1" && t.Format != "DXT5") || (t.Flags&0xE0000000 != 0 && t.Flags&0xE0000000 != 0x60000000) {
			return nil, nil, nil, fmt.Errorf("%s: texture %s of %s has format %q and compression %#x, which are not supported", t.Pack, tex, level, t.Format, t.Flags>>29)
		}
		ret[level] = t
	}
	return ret, unsure, missing, nil
}

func readTexturePack(l *wtcontent.GameFilesLoader, files wtcontent.GameFilesProvider, pack string) (_ map[string]TankMap, err error) {
	dir, file := path.Split(pack)
	paths, err := l.Paths(dir + "grp_hdr.vromfs.bin")
	if err == nil && !slices.Contains(paths, file+"cache.bin") {
		err = fs.ErrNotExist
	}
	var h []byte
	if err == nil {
		h, err = l.File(dir+"grp_hdr.vromfs.bin", file+"cache.bin")
	}
	if err != nil {
		return nil, fmt.Errorf("header copy %s in %sgrp_hdr.vromfs.bin: %w", file+"cache.bin", dir, err)
	}
	f, err := files.Open(pack)
	if err != nil {
		return nil, fmt.Errorf("texture pack %s: %w", pack, err)
	}
	defer func() {
		err = errors.Join(err, f.Close())
	}()
	if st, ok := f.(fs.File); ok {
		fi, err := st.Stat()
		if err != nil {
			return nil, fmt.Errorf("texture pack %s: %w", pack, err)
		}
		if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("texture pack %s: not a regular file", pack)
		}
	}
	ph := make([]byte, len(h))
	if _, err := io.ReadFull(f, ph); err != nil {
		return nil, fmt.Errorf("texture pack %s: read header: %w", pack, err)
	}
	if !bytes.Equal(ph, h) {
		return nil, fmt.Errorf("texture pack %s: header does not match its copy in %sgrp_hdr.vromfs.bin", pack, dir)
	}
	packSize, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("texture pack %s: %w", pack, err)
	}
	le := binary.LittleEndian
	if len(h) < 0x48 || string(h[:4]) != "DxP2" {
		return nil, fmt.Errorf("%s: not a DxP2 header", pack)
	}
	cnt := int(le.Uint32(h[8:]))
	names := int(le.Uint32(h[0x10:])) + 0x10
	hdrs := int(le.Uint32(h[0x20:])) + 0x10
	recs := int(le.Uint32(h[0x30:])) + 0x10
	if names+cnt*8 > len(h) || hdrs+cnt*0x20 > len(h) || recs+cnt*0x18 > len(h) {
		return nil, fmt.Errorf("%s: header tables are out of bounds", pack)
	}
	ret := map[string]TankMap{}
	for i := range cnt {
		no := le.Uint64(h[names+i*8:]) + 0x10
		if no >= uint64(len(h)) {
			return nil, fmt.Errorf("%s: name %d is out of bounds", pack, i)
		}
		end := bytes.IndexByte(h[no:], 0)
		if end < 0 {
			return nil, fmt.Errorf("%s: name %d has no end", pack, i)
		}
		name, _, _ := strings.Cut(string(h[no:no+uint64(end)]), "*")
		d := h[hdrs+i*0x20:]
		r := h[recs+i*0x18:]
		size := int(le.Uint32(r[16:]))
		if size == 0 {
			continue
		}
		if int64(le.Uint32(r[12:]))+int64(size) > packSize {
			return nil, fmt.Errorf("texture pack %s: texture %s is out of the file (%d bytes)", pack, name, packSize)
		}
		ret[name] = TankMap{
			Pack:    pack,
			Offset:  int64(le.Uint32(r[12:])),
			Size:    size,
			Format:  string(d[4:8]),
			Flags:   le.Uint32(d[8:]),
			Width:   int(le.Uint16(d[12:])),
			Height:  int(le.Uint16(d[14:])),
			Levels:  int(d[16]),
			MemSize: int(le.Uint32(d[24:])),
		}
	}
	return ret, nil
}

func (t TankMap) ReadBody(files wtcontent.GameFilesProvider) ([]byte, error) {
	f, err := files.Open(t.Pack)
	if err != nil {
		return nil, err
	}
	body := make([]byte, t.Size)
	_, err = f.Seek(t.Offset, io.SeekStart)
	if err == nil {
		_, err = io.ReadFull(f, body)
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t.Pack, err)
	}
	return body, nil
}

func (t TankMap) Decode(body []byte, maxWidth int) (*image.NRGBA, error) {
	var raw []byte
	var err error
	switch t.Flags & 0xE0000000 {
	case 0:
		raw = body
	case 0x60000000:
		raw, err = oodle.Decompress(body, t.MemSize)
		if err != nil {
			return nil, fmt.Errorf("%s at %d: %w", t.Pack, t.Offset, err)
		}
	default:
		return nil, fmt.Errorf("%s at %d: compression %#x is not supported", t.Pack, t.Offset, t.Flags>>29)
	}
	blockSize := 8
	switch t.Format {
	case "DXT1":
	case "DXT5":
		blockSize = 16
	default:
		return nil, fmt.Errorf("%s at %d: format %q is not supported", t.Pack, t.Offset, t.Format)
	}
	mipSize := func(i int) int {
		return max(1, (t.Width>>i+3)/4) * max(1, (t.Height>>i+3)/4) * blockSize
	}
	level := 0
	for level < t.Levels-1 && t.Width>>level > maxWidth {
		level++
	}
	ofs := 0
	for i := range t.Levels {
		// 0x40000 stores the smallest mip first
		if (t.Flags&0x40000 == 0 && i < level) || (t.Flags&0x40000 != 0 && i > level) {
			ofs += mipSize(i)
		}
	}
	w, h := max(1, t.Width>>level), max(1, t.Height>>level)
	if ofs+mipSize(level) > len(raw) {
		return nil, fmt.Errorf("%s at %d: mip %d is out of bounds", t.Pack, t.Offset, level)
	}
	data := raw[ofs:]
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	bw := (w + 3) / 4
	for by := range (h + 3) / 4 {
		for bx := range bw {
			blk := data[(by*bw+bx)*blockSize:]
			alpha := [8]uint8{255, 255, 255, 255, 255, 255, 255, 255}
			var alphaIdx uint64
			if blockSize == 16 {
				a0, a1 := int(blk[0]), int(blk[1])
				alpha[0], alpha[1] = blk[0], blk[1]
				if a0 > a1 {
					for i := 2; i < 8; i++ {
						alpha[i] = uint8(((8-i)*a0 + (i-1)*a1) / 7)
					}
				} else {
					for i := 2; i < 6; i++ {
						alpha[i] = uint8(((6-i)*a0 + (i-1)*a1) / 5)
					}
					alpha[6], alpha[7] = 0, 255
				}
				alphaIdx = binary.LittleEndian.Uint64(blk) >> 16
				blk = blk[8:]
			}
			c0, c1 := binary.LittleEndian.Uint16(blk), binary.LittleEndian.Uint16(blk[2:])
			fourColors := c0 > c1 || blockSize == 16
			var pal [4][4]uint8
			for i, c := range [2]uint16{c0, c1} {
				r, g, b := uint8(c>>11), uint8(c>>5&63), uint8(c&31)
				pal[i] = [4]uint8{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2, 255}
			}
			for ch := range 3 {
				a, b := int(pal[0][ch]), int(pal[1][ch])
				if fourColors {
					pal[2][ch], pal[3][ch] = uint8((2*a+b)/3), uint8((a+2*b)/3)
				} else {
					pal[2][ch] = uint8((a + b) / 2)
				}
			}
			pal[2][3] = 255
			if fourColors {
				pal[3][3] = 255
			}
			idx := binary.LittleEndian.Uint32(blk[4:])
			for p := range 16 {
				x, y := bx*4+p%4, by*4+p/4
				if x >= w || y >= h {
					continue
				}
				c := pal[idx>>(2*p)&3]
				if blockSize == 16 {
					c[3] = alpha[alphaIdx>>(3*p)&7]
				}
				im.SetNRGBA(x, y, color.NRGBA{c[0], c[1], c[2], c[3]})
			}
		}
	}
	return im, nil
}
