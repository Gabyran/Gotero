package ocr

import (
	"bytes"
	"errors"
	"image"
	"reflect"
	"testing"
)

func TestIPCReqRoundTrip(t *testing.T) {
	want := ipcReqHeader{
		Format:    ipcFmtEncoded,
		Level:     LevelFast,
		Width:     2480,
		Height:    3508,
		Stride:    9920,
		DataLen:   123456,
		ShmSize:   8 << 20,
		Languages: []string{"zh-Hans", "en-US"},
	}
	var buf bytes.Buffer
	if err := writeIPCReq(&buf, want); err != nil {
		t.Fatal(err)
	}
	got, err := readIPCReq(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestIPCRespRoundTrip(t *testing.T) {
	want := []Line{
		{
			Text:       "先秦典籍 Hello",
			Confidence: 0.9875,
			Bounds:     image.Rect(10, 20, 400, 60),
			Words: []Word{
				{Text: "先", Bounds: image.Rect(10, 20, 40, 60)},
				{Text: "Hello", Bounds: image.Rect(200, 20, 400, 60)},
			},
		},
		{
			Text:       "Second line",
			Confidence: 0.5,
			Bounds:     image.Rect(0, 80, 300, 110),
		},
	}
	var buf bytes.Buffer
	if err := writeIPCResp(&buf, want, nil); err != nil {
		t.Fatal(err)
	}
	got, err := readIPCResp(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestIPCRespErrorRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := writeIPCResp(&buf, nil, errors.New("boom error")); err != nil {
		t.Fatal(err)
	}
	_, err := readIPCResp(&buf)
	if err == nil || err.Error() != "boom error" {
		t.Fatalf("err = %v", err)
	}
	var appErr *ipcAppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *ipcAppError, got %T", err)
	}
}

func TestIPCReqInvalidMagic(t *testing.T) {
	bad := make([]byte, ipcReqHeaderSize)
	if _, err := readIPCReq(bytes.NewReader(bad)); err == nil {
		t.Fatal("expected error on invalid magic")
	}
}
