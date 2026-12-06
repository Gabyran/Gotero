package langtr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type recorded struct {
	method   string
	path     string
	query    url.Values
	header   http.Header
	body     []byte
	form     url.Values
	jsonBody map[string]any
}

func serve(t *testing.T, status int, reply string, rec *recorded) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.method, rec.path, rec.query, rec.header, rec.body = r.Method, r.URL.Path, r.URL.Query(), r.Header.Clone(), body
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			rec.form, _ = url.ParseQuery(string(body))
		}
		var m map[string]any
		if json.Unmarshal(body, &m) == nil {
			rec.jsonBody = m
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGoogleRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `[[["你好，世界","Hello world",null,null,10]],null,"en",null,null,null,1.0,[]]`, rec)
	svc, err := New(Options{Provider: Google, Client: srv.Client(), Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hello world", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好，世界" || res.Detected != "en" {
		t.Fatalf("result = %+v", res)
	}
	if rec.query.Get("client") != "gtx" || rec.query.Get("sl") != "auto" || rec.query.Get("tl") != "zh-CN" {
		t.Fatalf("query = %v", rec.query)
	}
	if rec.query.Get("q") != "Hello world" {
		t.Fatalf("q = %q", rec.query.Get("q"))
	}
}

func TestGoogleServerErrorMapsToAuth(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 403, `forbidden`, rec)
	svc, _ := New(Options{Provider: Google, Client: srv.Client(), Endpoint: srv.URL})
	_, err := svc.Translate(context.Background(), Request{Text: "hola"})
	if !IsKind(err, ErrAuth) {
		t.Fatalf("error = %v", err)
	}
}

func TestEdgeFetchesTokenThenTranslates(t *testing.T) {
	authRec := &recorded{}
	authSrv := serve(t, 200, "eyJhbGciOiJIUzI1NiJ9.token.payload", authRec)
	rec := &recorded{}
	srv := serve(t, 200, `[{"detectedLanguage":{"language":"es","score":1.0},"translations":[{"text":"你好","to":"zh-Hans"}]}]`, rec)
	svc, err := New(Options{
		Provider: Edge,
		Client:   srv.Client(),
		Endpoint: authSrv.URL,
		Cred:     Credential{BaseURL: srv.URL + "/translate"},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.header.Get("Authorization"); got != "Bearer eyJhbGciOiJIUzI1NiJ9.token.payload" {
		t.Fatalf("authorization = %q", got)
	}
	if rec.query.Get("api-version") != "3.0" || rec.query.Get("to") != "zh-Hans" {
		t.Fatalf("query = %v", rec.query)
	}
	var body []map[string]string
	if err := json.Unmarshal(rec.body, &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 1 || body[0]["Text"] != "Hola" {
		t.Fatalf("body = %s", rec.body)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestEdgeTokenIsReused(t *testing.T) {
	authRec := &recorded{}
	authSrv := serve(t, 200, "eyJtoken", authRec)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		io.WriteString(w, `[{"translations":[{"text":"你好"}]}]`)
	}))
	defer srv.Close()
	svc, _ := New(Options{Provider: Edge, Client: srv.Client(), Endpoint: authSrv.URL, Cred: Credential{BaseURL: srv.URL}})
	for i := 0; i < 2; i++ {
		if _, err := svc.Translate(context.Background(), Request{Text: "Hola"}); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 2 {
		t.Fatalf("translate hits = %d", hits)
	}
}

func TestDeepLEndpointsByKeySuffix(t *testing.T) {
	free, err := newDeepL(Options{Cred: Credential{Key: "abc:fx"}})
	if err != nil {
		t.Fatal(err)
	}
	if free.endpoint != deeplFreeEndpoint {
		t.Fatalf("free endpoint = %s", free.endpoint)
	}
	pro, err := newDeepL(Options{Cred: Credential{Key: "abc"}})
	if err != nil {
		t.Fatal(err)
	}
	if pro.endpoint != deeplProEndpoint {
		t.Fatalf("pro endpoint = %s", pro.endpoint)
	}
	if _, err := newDeepL(Options{}); err == nil {
		t.Fatal("missing key should fail")
	}
}

func TestDeepLRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"translations":[{"detected_source_language":"ES","text":"你好"}]}`, rec)
	svc, err := New(Options{Provider: DeepL, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{Key: "key:fx"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.header.Get("Authorization") != "DeepL-Auth-Key key:fx" {
		t.Fatalf("authorization = %q", rec.header.Get("Authorization"))
	}
	texts, _ := rec.jsonBody["text"].([]any)
	if len(texts) != 1 || texts[0] != "Hola" {
		t.Fatalf("body = %s", rec.body)
	}
	if rec.jsonBody["target_lang"] != "ZH-HANS" {
		t.Fatalf("target = %v", rec.jsonBody["target_lang"])
	}
	if _, ok := rec.jsonBody["source_lang"]; ok {
		t.Fatal("source_lang should be omitted for auto")
	}
	if res.Text != "你好" || res.Detected != "ES" {
		t.Fatalf("result = %+v", res)
	}
}

func TestDeepLQuotaMapsToQuota(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 456, `{"message":"Quota exceeded"}`, rec)
	svc, _ := New(Options{Provider: DeepL, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{Key: "k"}})
	_, err := svc.Translate(context.Background(), Request{Text: "Hola"})
	if !IsKind(err, ErrQuota) {
		t.Fatalf("error = %v", err)
	}
}

func TestDeepLXRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"code":200,"data":"你好","source_lang":"ES","alternatives":[]}`, rec)
	svc, err := New(Options{Provider: DeepLX, Client: srv.Client(), Cred: Credential{BaseURL: srv.URL + "/translate", Token: "tok"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.path != "/translate" || rec.header.Get("Authorization") != "Bearer tok" {
		t.Fatalf("path = %q auth = %q", rec.path, rec.header.Get("Authorization"))
	}
	if rec.jsonBody["text"] != "Hola" || rec.jsonBody["source_lang"] != "auto" || rec.jsonBody["target_lang"] != "ZH" {
		t.Fatalf("body = %s", rec.body)
	}
	if res.Text != "你好" || res.Detected != "ES" {
		t.Fatalf("result = %+v", res)
	}
}

func TestDeepLXWithoutTokenAndErrors(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"code":429,"message":"too many"}`, rec)
	svc, err := New(Options{Provider: DeepLX, Client: srv.Client(), Cred: Credential{BaseURL: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Translate(context.Background(), Request{Text: "Hola", From: "es", To: "en"})
	if !IsKind(err, ErrRateLimit) {
		t.Fatalf("error = %v", err)
	}
	if rec.header.Get("Authorization") != "" || rec.jsonBody["source_lang"] != "ES" {
		t.Fatalf("auth = %q body = %s", rec.header.Get("Authorization"), rec.body)
	}
	if _, err := New(Options{Provider: DeepLX, Cred: Credential{BaseURL: "ftp://x"}}); err == nil {
		t.Fatal("non-http endpoint should fail")
	}
}

func TestBaiduRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"from":"es","to":"zh","trans_result":[{"src":"Hola","dst":"你好"}]}`, rec)
	now := func() time.Time { return time.Unix(1700000000, 0) }
	svc, err := New(Options{Provider: Baidu, Client: srv.Client(), Endpoint: srv.URL,
		Cred: Credential{AppID: "appid1", Key: "secret1"}, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", From: "es", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.method != http.MethodPost {
		t.Fatalf("method = %s", rec.method)
	}
	if rec.form.Get("q") != "Hola" || rec.form.Get("appid") != "appid1" {
		t.Fatalf("form = %v", rec.form)
	}
	if rec.form.Get("from") != "spa" || rec.form.Get("to") != "zh" {
		t.Fatalf("languages = %v", rec.form)
	}
	salt := rec.form.Get("salt")
	if salt != "1700000000000" {
		t.Fatalf("salt = %s", salt)
	}
	if want := baiduSign("appid1", "Hola", salt, "secret1"); rec.form.Get("sign") != want {
		t.Fatalf("sign = %s, want %s", rec.form.Get("sign"), want)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestBaiduErrorsMap(t *testing.T) {
	cases := map[string]Kind{
		"52003": ErrAuth,
		"54001": ErrAuth,
		"54003": ErrRateLimit,
		"54004": ErrQuota,
		"58001": ErrUnsupported,
	}
	for code, want := range cases {
		rec := &recorded{}
		srv := serve(t, 200, `{"error_code":"`+code+`","error_msg":"x"}`, rec)
		svc, _ := New(Options{Provider: Baidu, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{AppID: "a", Key: "b"}})
		_, err := svc.Translate(context.Background(), Request{Text: "Hola"})
		if !IsKind(err, want) {
			t.Errorf("code %s mapped to %v, want %v", code, err, want)
		}
	}
}

func TestTencentRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"Response":{"TargetText":"你好","Source":"es","Target":"zh","RequestId":"abc"}}`, rec)
	now := func() time.Time { return time.Unix(1700000000, 0) }
	svc, err := New(Options{Provider: Tencent, Client: srv.Client(), Endpoint: srv.URL,
		Cred: Credential{SecretID: "AKID1", SecretKey: "sk1"}, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.header.Get("X-TC-Action") != "TextTranslate" || rec.header.Get("X-TC-Version") != "2018-03-21" {
		t.Fatalf("headers = %v", rec.header)
	}
	if rec.header.Get("X-TC-Timestamp") != "1700000000" {
		t.Fatalf("timestamp = %s", rec.header.Get("X-TC-Timestamp"))
	}
	auth := rec.header.Get("Authorization")
	if !strings.HasPrefix(auth, "TC3-HMAC-SHA256 Credential=AKID1/2023-11-14/tmt/tc3_request") ||
		!strings.Contains(auth, "SignedHeaders=content-type;host;x-tc-action") {
		t.Fatalf("authorization = %s", auth)
	}
	if rec.jsonBody["SourceText"] != "Hola" || rec.jsonBody["Source"] != "auto" || rec.jsonBody["Target"] != "zh" {
		t.Fatalf("body = %s", rec.body)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestTencentSignatureErrorMapsToAuth(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"Response":{"Error":{"Code":"AuthFailure.SignatureFailure","Message":"bad"},"RequestId":"x"}}`, rec)
	svc, _ := New(Options{Provider: Tencent, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{SecretID: "a", SecretKey: "b"}})
	_, err := svc.Translate(context.Background(), Request{Text: "Hola"})
	if !IsKind(err, ErrAuth) {
		t.Fatalf("error = %v", err)
	}
}

func TestYoudaoRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"errorCode":"0","query":"Hola","translation":["你好"],"l":"es2zh-CHS"}`, rec)
	now := func() time.Time { return time.Unix(1700000000, 0) }
	svc, err := New(Options{Provider: Youdao, Client: srv.Client(), Endpoint: srv.URL,
		Cred: Credential{AppID: "appid1", Key: "secret1"}, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.form.Get("appKey") != "appid1" || rec.form.Get("signType") != "v3" {
		t.Fatalf("form = %v", rec.form)
	}
	if rec.form.Get("to") != "zh-CHS" || rec.form.Get("from") != "auto" {
		t.Fatalf("languages = %v", rec.form)
	}
	if rec.form.Get("curtime") != "1700000000" {
		t.Fatalf("curtime = %s", rec.form.Get("curtime"))
	}
	want := youdaoSign("appid1", "Hola", rec.form.Get("salt"), "1700000000", "secret1")
	if rec.form.Get("sign") != want {
		t.Fatalf("sign = %s, want %s", rec.form.Get("sign"), want)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestYoudaoSignErrorMapsToAuth(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"errorCode":"202"}`, rec)
	svc, _ := New(Options{Provider: Youdao, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{AppID: "a", Key: "b"}})
	_, err := svc.Translate(context.Background(), Request{Text: "Hola"})
	if !IsKind(err, ErrAuth) {
		t.Fatalf("error = %v", err)
	}
}

func TestCaiyunRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"target":["你好"],"confidence":0.9,"rc":0}`, rec)
	svc, err := New(Options{Provider: Caiyun, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{Token: "tok"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.header.Get("x-authorization") != "token tok" {
		t.Fatalf("authorization = %q", rec.header.Get("x-authorization"))
	}
	if rec.jsonBody["trans_type"] != "auto2zh" {
		t.Fatalf("trans_type = %v", rec.jsonBody["trans_type"])
	}
	src, _ := rec.jsonBody["source"].([]any)
	if len(src) != 1 || src[0] != "Hola" {
		t.Fatalf("source = %v", rec.jsonBody["source"])
	}
	if res.Text != "你好" {
		t.Fatalf("result = %+v", res)
	}
}

func TestNiutransRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"code":200,"data":{"tgt_text":"你好","from":"es"}}`, rec)
	svc, err := New(Options{Provider: Niutrans, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{Key: "nimt-key"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.query.Get("apikey") != "nimt-key" {
		t.Fatalf("query = %v", rec.query)
	}
	if rec.jsonBody["src_text"] != "Hola" || rec.jsonBody["to"] != "zh" || rec.jsonBody["from"] != "auto" {
		t.Fatalf("body = %s", rec.body)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestNiutransLegacyReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"tgt_text":"你好","from":"es"}`, rec)
	svc, _ := New(Options{Provider: Niutrans, Client: srv.Client(), Endpoint: srv.URL, Cred: Credential{Key: "k"}})
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好" || res.Detected != "es" {
		t.Fatalf("result = %+v", res)
	}
}

func TestOpenAIRequestAndReply(t *testing.T) {
	rec := &recorded{}
	srv := serve(t, 200, `{"choices":[{"message":{"role":"assistant","content":"你好"}}]}`, rec)
	svc, err := New(Options{Provider: OpenAI, Client: srv.Client(),
		Cred: Credential{BaseURL: srv.URL + "/v1", Key: "sk-test", Model: "deepseek-chat"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Translate(context.Background(), Request{Text: "Hola", To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.path != "/v1/chat/completions" {
		t.Fatalf("path = %s", rec.path)
	}
	if rec.header.Get("Authorization") != "Bearer sk-test" {
		t.Fatalf("authorization = %q", rec.header.Get("Authorization"))
	}
	if rec.jsonBody["model"] != "deepseek-chat" || rec.jsonBody["stream"] != false {
		t.Fatalf("body = %s", rec.body)
	}
	msgs, _ := rec.jsonBody["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %v", rec.jsonBody["messages"])
	}
	first := msgs[0].(map[string]any)
	if !strings.Contains(first["content"].(string), "只输出译文") {
		t.Fatalf("system prompt = %v", first["content"])
	}
	if res.Text != "你好" {
		t.Fatalf("result = %+v", res)
	}
}

func TestOpenAIRequiresModel(t *testing.T) {
	if _, err := New(Options{Provider: OpenAI, Cred: Credential{BaseURL: "http://x/v1"}}); err == nil {
		t.Fatal("missing model should fail")
	}
}

func TestEdgeBingWebTranslatorDirectFlow(t *testing.T) {
	var pageHits, trHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/translator":
			pageHits++
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<div data-iid="translator.5023"></div><script>IG:"TESTIG1234";var params_AbusePreventionHelper = [1700000000,"tok-abc",3600000];</script>`)
		case "/ttranslatev3":
			trHits++
			_ = r.ParseForm()
			if r.URL.Query().Get("IG") != "TESTIG1234" || r.Form.Get("token") != "tok-abc" || r.Form.Get("key") != "1700000000" {
				http.Error(w, "bad token", 403)
				return
			}
			if r.Form.Get("fromLang") != "auto-detect" || r.Form.Get("to") != "zh-Hans" {
				http.Error(w, "bad langs", 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[{"detectedLanguage":{"language":"en"},"translations":[{"text":"注意力就是一切","to":"zh-Hans"}]}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, err := New(Options{
		Provider: Edge,
		Client:   srv.Client(),
		Endpoint: srv.URL + "/translator",
	})
	if err != nil {
		t.Fatal(err)
	}
	res1, err := svc.Translate(context.Background(), Request{Text: "Attention Is All You Need", To: "zh-CN"})
	if err != nil {
		t.Fatalf("first translate: %v", err)
	}
	if res1.Text != "注意力就是一切" || res1.Detected != "en" {
		t.Fatalf("res1 = %+v", res1)
	}
	// Second call must reuse cached Bing web token without refetching HTML.
	if _, err := svc.Translate(context.Background(), Request{Text: "Hello", To: "zh-CN"}); err != nil {
		t.Fatalf("second translate: %v", err)
	}
	if pageHits != 1 || trHits != 2 {
		t.Fatalf("pageHits=%d trHits=%d, want 1 and 2", pageHits, trHits)
	}
}

func TestMissingCredentialsFailFast(t *testing.T) {
	for _, p := range []Provider{Baidu, Tencent, Youdao, Caiyun, Niutrans, DeepL, DeepLX, OpenAI} {
		if _, err := New(Options{Provider: p}); err == nil {
			t.Errorf("%s accepted empty credentials", p)
		}
	}
}
