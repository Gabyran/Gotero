package nreader

import "gotero/internal/pdfapi"

func RotatePageSize(size pdfapi.Size, deg int) pdfapi.Size {
	if pdfapi.NormalizeRotate(deg)%180 == 90 {
		return pdfapi.Size{W: size.H, H: size.W}
	}
	return size
}

func RotatePagePoint(size pdfapi.Size, deg int, x, y float32) (float32, float32) {
	switch pdfapi.NormalizeRotate(deg) {
	case 90:
		return size.H - y, x
	case 180:
		return size.W - x, size.H - y
	case 270:
		return y, size.W - x
	}
	return x, y
}

func RotatePageRect(size pdfapi.Size, deg int, r pdfapi.Rect) pdfapi.Rect {
	x0, y0 := RotatePagePoint(size, deg, r.X0, r.Y0)
	x1, y1 := RotatePagePoint(size, deg, r.X1, r.Y1)
	return pdfapi.Rect{X0: min(x0, x1), Y0: min(y0, y1), X1: max(x0, x1), Y1: max(y0, y1)}
}
