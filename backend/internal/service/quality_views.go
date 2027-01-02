package service

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Zero-based indices in the 108-frame recording. Unequal gaps reduce the
// risk of repeatedly sampling one phase of a crank or a wheel's spokes.
var qualityFrameIndices = [...]int{0, 3, 8, 16, 23, 28, 34, 43, 47, 53, 60, 67, 72, 79, 86, 93, 100, 107}

func qualitySampleIndices() string {
	ids := make([]string, len(qualityFrameIndices))
	for i, index := range qualityFrameIndices {
		ids[i] = strconv.Itoa(index)
	}
	return strings.Join(ids, ",")
}

func qualitySampleTimes() []int {
	ms := make([]int, len(qualityFrameIndices))
	for i, index := range qualityFrameIndices {
		// Seek into the middle of the sample, away from decoder boundaries.
		ms[i] = (1000*index + 500) / 18
	}
	return ms
}

type qualityViews struct {
	images [][]byte
	static bool
}

// The renderer has a fixed 960x640 viewport. Keep the complete frame so
// the judge can check off-centre subjects or occlusions in every crop.
var qualityRegions = [...]image.Rectangle{
	image.Rect(0, 0, 960, 640),
	image.Rect(168, 8, 792, 424),
	image.Rect(96, 256, 864, 640),
	image.Rect(300, 304, 660, 544),
}

// One-based sample numbers, shared by the contact sheet, prompt and validator.
// Keep the full width so the crank and rear hub stay together in either direction.
var qualityChainFrames = [...]int{1, 6, 12, 17}
var qualityChainRegion = image.Rect(0, 224, 960, 640)

const qualitySheetCount = len(qualityRegions) + 1

func (v *qualityViews) build(ctx context.Context, dir string) error {
	const cols, width, gap, caption = 6, 336, 3, 26
	var sheets [len(qualityRegions)]*image.RGBA
	for i, region := range qualityRegions {
		h := width*region.Dy()/region.Dx() + caption
		sheets[i] = image.NewRGBA(image.Rect(0, 0, cols*(width+gap)-gap, 3*h))
	}
	cw, ch := qualityChainRegion.Dx(), qualityChainRegion.Dy()+caption
	chain := image.NewRGBA(image.Rect(0, 0, 2*cw+gap, 2*ch))
	chainIndex := 0
	// Decode each original sample once. The numbered strip stays outside
	// the picture so the label never obscures a wheel, pedal or foot.
	for n, index := range qualityFrameIndices {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("sample-%d.jpg", index)))
		if err != nil {
			return err
		}
		frame, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil || frame.Bounds() != qualityRegions[0] {
			return fmt.Errorf("采样帧 %d 尺寸或内容无效", n+1)
		}
		label := image.NewRGBA(image.Rect(0, 0, 16, 13))
		d := font.Drawer{Dst: label, Src: image.NewUniform(color.White), Face: basicfont.Face7x13, Dot: fixed.P(1, 11)}
		d.DrawString(fmt.Sprintf("%02d", n+1))
		for i, dst := range sheets {
			h := dst.Bounds().Dy() / 3
			x, y := n%cols*(width+gap), n/cols*h
			draw.NearestNeighbor.Scale(dst, image.Rect(x, y, x+32, y+caption), label, label.Bounds(), draw.Src, nil)
			draw.ApproxBiLinear.Scale(dst, image.Rect(x, y+caption, x+width, y+h), frame, qualityRegions[i], draw.Src, nil)
		}
		if chainIndex < len(qualityChainFrames) && n+1 == qualityChainFrames[chainIndex] {
			x, y := chainIndex%2*(cw+gap), chainIndex/2*ch
			draw.NearestNeighbor.Scale(chain, image.Rect(x, y, x+32, y+caption), label, label.Bounds(), draw.Src, nil)
			// Thin chain strands can vanish when the wider wheel view is downscaled.
			draw.Draw(chain, image.Rect(x, y+caption, x+cw, y+ch), frame, qualityChainRegion.Min, draw.Src)
			chainIndex++
		}
	}
	images := make([][]byte, qualitySheetCount)
	for i, sheet := range append(sheets[:], chain) {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, sheet, &jpeg.Options{Quality: 90}); err != nil {
			return err
		}
		images[i] = buf.Bytes()
	}
	_, err := os.Stat(filepath.Join(dir, "static"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	v.static, v.images = err == nil, images
	return nil
}
