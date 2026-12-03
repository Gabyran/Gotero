package langtr

import (
	"encoding/hex"
	"testing"
	"time"
)

func TestBaiduSignMatchesOfficialSample(t *testing.T) {
	got := baiduSign("2015063000000001", "apple", "1435660288", "12345678")
	want := "f89f9594663708c1605f3d736d01d2d4"
	if got != want {
		t.Fatalf("baidu sign = %s, want %s", got, want)
	}
}

func TestYoudaoTailMatchesDocExamples(t *testing.T) {
	cases := []struct{ in, want string }{
		{"apple", "apple"},
		{"Hola mundo, doce", "Hola mundo, doce"},
		{"您好，欢迎再次使用有道智云文本翻译API接口服务", "您好，欢迎再次使用有24本翻译API接口服务"},
	}
	for _, c := range cases {
		if got := youdaoTail(c.in); got != c.want {
			t.Errorf("youdaoTail(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestYoudaoSignVector(t *testing.T) {
	got := youdaoSign("gotero-app", "Hola mundo, traducción.", "1700000000000", "1700000000", "gotero-secret")
	want := "df8809ed76a751b6ff6710ec1bb8819d3503c6959656ada8a5f6b55df96e9822"
	if got != want {
		t.Fatalf("youdao sign = %s, want %s", got, want)
	}
}

func docTC3Input() tc3Input {
	return tc3Input{
		Service: "cvm",
		Host:    "cvm.tencentcloudapi.com",
		Action:  "DescribeInstances",
		Version: "2017-03-12",
		Payload: `{"Limit": 1, "Filters": [{"Values": ["\u672a\u547d\u540d"], "Name": "instance-name"}]}`,
		Time:    time.Unix(1551113065, 0).UTC(),
	}
}

func TestTC3OfficialPayloadAndCanonicalHash(t *testing.T) {
	in := docTC3Input()
	if got, want := sha256Hex(in.Payload), "35e9c5b0e3ae67532d3c9f17ead6c90222632e5b1ff7f6e89887f1398934f064"; got != want {
		t.Fatalf("hashed payload = %s, want %s", got, want)
	}
	wantCanonical := "POST\n/\n\n" +
		"content-type:application/json; charset=utf-8\n" +
		"host:cvm.tencentcloudapi.com\n" +
		"x-tc-action:describeinstances\n" +
		"\n" +
		"content-type;host;x-tc-action\n" +
		"35e9c5b0e3ae67532d3c9f17ead6c90222632e5b1ff7f6e89887f1398934f064"
	if got := tc3CanonicalRequest(in); got != wantCanonical {
		t.Fatalf("canonical request = %q, want %q", got, wantCanonical)
	}
	if got, want := sha256Hex(wantCanonical), "7019a55be8395899b900fb5564e4200d984910f34794a27cb3fb7d10ff6a1e84"; got != want {
		t.Fatalf("hashed canonical = %s, want %s", got, want)
	}
}

func TestTC3OfficialStringToSignAndSignature(t *testing.T) {
	in := docTC3Input()
	hashed := "7019a55be8395899b900fb5564e4200d984910f34794a27cb3fb7d10ff6a1e84"
	wantToSign := "TC3-HMAC-SHA256\n1551113065\n2019-02-25/cvm/tc3_request\n" + hashed
	if got := tc3StringToSign(in, hashed); got != wantToSign {
		t.Fatalf("string to sign = %q, want %q", got, wantToSign)
	}
	signingKey, err := hex.DecodeString("b596b923aad85185e2d1f6659d2a062e0a86731226e021e61bfe06f7ed05f5af")
	if err != nil {
		t.Fatal(err)
	}
	got := tc3Signature(signingKey, wantToSign)
	want := "10b1a37a7301a02ca19a647ad722d5e43b4b3cff309d421d85b46093f6ab6c4f"
	if got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
}

func TestTC3AuthorizationVector(t *testing.T) {
	in := tc3Input{
		Service: "tmt",
		Host:    "tmt.tencentcloudapi.com",
		Action:  "TextTranslate",
		Version: "2018-03-21",
		Payload: `{"ProjectId":0,"Source":"auto","SourceText":"Hola mundo","Target":"zh"}`,
		Time:    time.Unix(1700000000, 0).UTC(),
	}
	got := tc3Authorization("AKIDtestgotero", "gotero-secret-key", in)
	want := "TC3-HMAC-SHA256 Credential=AKIDtestgotero/2023-11-14/tmt/tc3_request, " +
		"SignedHeaders=content-type;host;x-tc-action, " +
		"Signature=93623a2607bbf083c421bc78beda917ef006274e536849f10950678419798448"
	if got != want {
		t.Fatalf("authorization = %s, want %s", got, want)
	}
}
