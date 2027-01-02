//go:build unit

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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQualityViews(t *testing.T) {
	dir := t.TempDir()
	frame := image.NewRGBA(qualityRegions[0])
	times := qualitySampleTimes()
	require.Len(t, times, 18)
	for n, id := range strings.Split(qualitySampleIndices(), ",") {
		require.Equal(t, qualityFrameIndices[n], times[n]*18/1000)
		// A light pedal against a dark background moves right in every sample.
		for y := 400; y < 450; y++ {
			for x := 325; x < 665; x++ {
				v := uint8(20)
				if x >= 340+n*14 && x < 370+n*14 {
					v = 245
				}
				frame.SetRGBA(x, y, color.RGBA{v, v, v, 255})
			}
		}
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, frame, nil))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "sample-"+id+".jpg"), buf.Bytes(), 0600))
	}
	var v qualityViews
	require.NoError(t, v.build(context.Background(), dir))
	require.Len(t, v.images, 5)
	require.False(t, v.static)
	for i, raw := range v.images[:len(qualityRegions)] {
		img, err := jpeg.Decode(bytes.NewReader(raw))
		require.NoError(t, err)
		h := img.Bounds().Dy() / 3
		w := (img.Bounds().Dx()+3)/6 - 3
		region := qualityRegions[i]
		for n := range 18 {
			x := (n % 6) * (w + 3)
			y := (n / 6) * h
			if i == 1 {
				continue
			}
			pos := x + (355+n*14-region.Min.X)*w/region.Dx()
			line := y + 26 + (410-region.Min.Y)*(h-26)/region.Dy()
			bright, _, _, _ := img.At(pos, line).RGBA()
			require.Greater(t, bright, uint32(52000), fmt.Sprint(i, n))
			dark, _, _, _ := img.At(pos+25, line).RGBA()
			require.Less(t, dark, uint32(12000))
		}
	}
	chain, err := jpeg.Decode(bytes.NewReader(v.images[4]))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1923, 884), chain.Bounds())
	for i, n := range []int{1, 6, 12, 17} {
		x := i%2*963 + 355 + (n-1)*14
		y := i/2*442 + 26 + 410 - 224
		bright, _, _, _ := chain.At(x, y).RGBA()
		require.Greater(t, bright, uint32(52000), fmt.Sprint(n))
		dark, _, _, _ := chain.At(x+25, y).RGBA()
		require.Less(t, dark, uint32(12000))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "static"), []byte("1"), 0600))
	require.NoError(t, v.build(context.Background(), dir))
	require.True(t, v.static)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample-0.jpg"), []byte("broken"), 0600))
	require.Error(t, v.build(context.Background(), dir))
}
