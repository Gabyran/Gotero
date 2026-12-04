package onnx

import (
	"image"
	"math"
	"sort"
)

// extractTextBoxes decodes a DBNet probability map [detH x detW] into axis-aligned
// text line bounding boxes mapped back to original image dimensions (origW x origH).
func extractTextBoxes(prob []float32, detW, detH, origW, origH int, thresh, boxThresh, unclipRatio float32) []image.Rectangle {
	if detW <= 0 || detH <= 0 || len(prob) < detW*detH || origW <= 0 || origH <= 0 {
		return nil
	}
	visited := make([]bool, detW*detH)
	queue := make([]int, 0, 256)

	sx := float64(origW) / float64(detW)
	sy := float64(origH) / float64(detH)

	var boxes []image.Rectangle
	for y := 0; y < detH; y++ {
		rowOff := y * detW
		for x := 0; x < detW; x++ {
			idx := rowOff + x
			if visited[idx] || prob[idx] < thresh {
				continue
			}
			visited[idx] = true
			queue = queue[:0]
			queue = append(queue, idx)

			minX, maxX := x, x
			minY, maxY := y, y
			var sumProb float64
			count := 0

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cy := cur / detW
				cx := cur - cy*detW
				sumProb += float64(prob[cur])
				count++
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}
				// 4-connected neighbors
				if cx > 0 {
					ni := cur - 1
					if !visited[ni] && prob[ni] >= thresh {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
				if cx+1 < detW {
					ni := cur + 1
					if !visited[ni] && prob[ni] >= thresh {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
				if cy > 0 {
					ni := cur - detW
					if !visited[ni] && prob[ni] >= thresh {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
				if cy+1 < detH {
					ni := cur + detW
					if !visited[ni] && prob[ni] >= thresh {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
			}

			bw := float64(maxX - minX + 1)
			bh := float64(maxY - minY + 1)
			if bw < 3 || bh < 3 {
				continue
			}
			if float32(sumProb/float64(count)) < boxThresh {
				continue
			}

			// DBNet unclip expansion: d = area * unclipRatio / perimeter.
			area := bw * bh
			perim := 2 * (bw + bh)
			d := area * float64(unclipRatio) / perim

			// Slightly more horizontal pad than vertical pad to preserve leading/trailing chars.
			dx := d * 1.1
			dy := d * 0.9

			x0 := int(math.Floor((float64(minX) - dx) * sx))
			y0 := int(math.Floor((float64(minY) - dy) * sy))
			x1 := int(math.Ceil((float64(maxX+1) + dx) * sx))
			y1 := int(math.Ceil((float64(maxY+1) + dy) * sy))

			if x0 < 0 {
				x0 = 0
			}
			if y0 < 0 {
				y0 = 0
			}
			if x1 > origW {
				x1 = origW
			}
			if y1 > origH {
				y1 = origH
			}
			if x1-x0 < 4 || y1-y0 < 4 {
				continue
			}
			boxes = append(boxes, image.Rect(x0, y0, x1, y1))
		}
	}

	sortBoxesReadingOrder(boxes)
	return boxes
}

func sortBoxesReadingOrder(boxes []image.Rectangle) {
	sort.SliceStable(boxes, func(i, j int) bool {
		a, b := boxes[i], boxes[j]
		half := min(a.Dy(), b.Dy()) / 2
		if absInt(a.Min.Y-b.Min.Y) <= half {
			return a.Min.X < b.Min.X
		}
		return a.Min.Y < b.Min.Y
	})
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
