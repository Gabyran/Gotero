package sync

import (
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
)

// WebDAVProviderID identifies a built-in mainstream WebDAV provider preset.
type WebDAVProviderID string

const (
	WebDAVProviderJianguoyun  WebDAVProviderID = "jianguoyun"
	WebDAVProviderInfiniCloud WebDAVProviderID = "infinicloud"
	WebDAVProviderNextcloud   WebDAVProviderID = "nextcloud"
	WebDAVProviderOwnCloud    WebDAVProviderID = "owncloud"
	WebDAVProviderKoofr       WebDAVProviderID = "koofr"
	WebDAVProviderSynology    WebDAVProviderID = "synology"
	WebDAVProviderAList       WebDAVProviderID = "alist"
	WebDAVProviderYandex      WebDAVProviderID = "yandex"
	WebDAVProviderPCloud      WebDAVProviderID = "pcloud"
	WebDAVProviderBox         WebDAVProviderID = "box"
	WebDAVProviderCustom      WebDAVProviderID = "custom"
)

var (
	ErrWebDAVEmptyURL            = errors.New("sync: webdav url is empty")
	ErrWebDAVInvalidURL          = errors.New("sync: invalid webdav url")
	ErrWebDAVPlaceholderURL      = errors.New("sync: webdav url contains unreplaced placeholder")
	ErrWebDAVInfiniCloudPortalURL = errors.New("sync: infinicloud web portal url is not a webdav endpoint")
)

// WebDAVProvider describes a mainstream WebDAV provider preset, its URL/credential
// guidance, and known protocol compatibility flags.
type WebDAVProvider struct {
	ID                   WebDAVProviderID
	Name                 string
	DefaultURL           string
	URLPlaceholder       string
	URLHint              string
	UsernamePlaceholder  string
	PasswordHint         string
	DisableDepthInfinity bool
}

var webdavProviders = []WebDAVProvider{
	{
		ID:                   WebDAVProviderJianguoyun,
		Name:                 "坚果云",
		DefaultURL:           "https://dav.jianguoyun.com/dav/Gotero/",
		URLPlaceholder:       "https://dav.jianguoyun.com/dav/Gotero/",
		UsernamePlaceholder:  "坚果云登录邮箱",
		PasswordHint:         "坚果云在「账户信息 → 安全选项 → 第三方应用管理」里生成，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderInfiniCloud,
		Name:                 "InfiniCLOUD",
		URLPlaceholder:       "https://<节点>.teracloud.jp/dav/Gotero/",
		URLHint:              "在 InfiniCLOUD「My Page → Apps Connection」开启连接后复制专属地址（形如 https://节点.teracloud.jp/dav/），可留根路径或附带子目录",
		UsernamePlaceholder:  "InfiniCLOUD 账号 ID",
		PasswordHint:         "在 InfiniCLOUD「My Page → Apps Connection」生成的 Apps Password，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderNextcloud,
		Name:                 "Nextcloud",
		URLPlaceholder:       "https://cloud.example.com/remote.php/dav/files/<用户名>/Gotero/",
		URLHint:              "可在 Nextcloud 网页端「文件 → 设置」复制 WebDAV 地址",
		UsernamePlaceholder:  "Nextcloud 用户名",
		PasswordHint:         "建议在 Nextcloud「个人设置 → 安全 → 设备与会话」生成专用应用密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderOwnCloud,
		Name:                 "ownCloud",
		URLPlaceholder:       "https://cloud.example.com/remote.php/dav/files/<用户名>/Gotero/",
		URLHint:              "可在 ownCloud 网页端「文件 → 设置」复制 WebDAV 地址",
		UsernamePlaceholder:  "ownCloud 用户名",
		PasswordHint:         "建议在 ownCloud「设置 → 安全」生成应用密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderKoofr,
		Name:                 "Koofr",
		DefaultURL:           "https://app.koofr.net/dav/Koofr/Gotero/",
		URLPlaceholder:       "https://app.koofr.net/dav/Koofr/Gotero/",
		UsernamePlaceholder:  "Koofr 登录邮箱",
		PasswordHint:         "在 Koofr「Preferences → Password → App passwords」生成应用密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderSynology,
		Name:                 "群晖 NAS",
		URLPlaceholder:       "https://nas.example.com:5006/Gotero/",
		URLHint:              "需在 DSM 套件中心安装并启用 WebDAV Server（默认 HTTPS 端口 5006）",
		UsernamePlaceholder:  "DSM 账号名",
		PasswordHint:         "填写有该共享文件夹读写权限的 DSM 账号密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderAList,
		Name:                 "AList / OpenList",
		URLPlaceholder:       "https://alist.example.com/dav/Gotero/",
		URLHint:              "填写服务的 /dav/ 路径，并在后台为该账号开启 WebDAV 读取与管理权限",
		UsernamePlaceholder:  "AList / OpenList 用户名",
		PasswordHint:         "填写该账号密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderYandex,
		Name:                 "Yandex Disk",
		DefaultURL:           "https://webdav.yandex.com/Gotero/",
		URLPlaceholder:       "https://webdav.yandex.com/Gotero/",
		UsernamePlaceholder:  "Yandex 账号或邮箱",
		PasswordHint:         "在 Yandex ID「Security → App passwords → Files (WebDAV)」生成应用密码，只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderPCloud,
		Name:                 "pCloud",
		DefaultURL:           "https://webdav.pcloud.com/Gotero/",
		URLPlaceholder:       "https://webdav.pcloud.com/Gotero/",
		URLHint:              "欧洲区账号请将地址改为 https://ewebdav.pcloud.com/Gotero/",
		UsernamePlaceholder:  "pCloud 登录邮箱",
		PasswordHint:         "填写 pCloud 账号密码（开启两步验证的账号可能不支持 WebDAV），只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                   WebDAVProviderBox,
		Name:                 "Box",
		DefaultURL:           "https://dav.box.com/dav/Gotero/",
		URLPlaceholder:       "https://dav.box.com/dav/Gotero/",
		UsernamePlaceholder:  "Box 登录邮箱",
		PasswordHint:         "填写 Box 账号密码（单点登录账号需先在账户设置中配置外部密码），只存在这台电脑上",
		DisableDepthInfinity: true,
	},
	{
		ID:                  WebDAVProviderCustom,
		Name:                "自定义 WebDAV",
		URLPlaceholder:      "https://dav.example.com/dav/Gotero/",
		URLHint:             "支持任意符合 WebDAV（RFC 4918）标准的网盘或自建服务",
		UsernamePlaceholder: "网盘账号或邮箱",
		PasswordHint:        "建议使用网盘生成的专用应用密码，只存在这台电脑上",
	},
}

// WebDAVProviders returns all built-in WebDAV provider presets in display order.
func WebDAVProviders() []WebDAVProvider {
	out := make([]WebDAVProvider, len(webdavProviders))
	copy(out, webdavProviders)
	return out
}

// WebDAVProviderByID looks up a built-in provider preset by ID.
func WebDAVProviderByID(id WebDAVProviderID) (WebDAVProvider, bool) {
	for _, p := range webdavProviders {
		if p.ID == id {
			return p, true
		}
	}
	return WebDAVProvider{}, false
}

// IsPresetDefaultWebDAVURL reports whether raw matches any provider's built-in DefaultURL.
func IsPresetDefaultWebDAVURL(raw string) bool {
	u := strings.TrimSpace(raw)
	if u == "" {
		return false
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	for _, p := range webdavProviders {
		if p.DefaultURL != "" && strings.EqualFold(u, p.DefaultURL) {
			return true
		}
	}
	return false
}

// DetectWebDAVProvider infers the provider preset from a WebDAV URL.
// Unrecognized URLs resolve to WebDAVProviderCustom.
func DetectWebDAVProvider(rawURL string) WebDAVProvider {
	custom, _ := WebDAVProviderByID(WebDAVProviderCustom)
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return custom
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return custom
	}
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	p := strings.ToLower(parsed.Path)

	id := WebDAVProviderCustom
	switch {
	case host == "jianguoyun.com" || strings.HasSuffix(host, ".jianguoyun.com"):
		id = WebDAVProviderJianguoyun
	case host == "teracloud.jp" || strings.HasSuffix(host, ".teracloud.jp") ||
		host == "infini-cloud.net" || strings.HasSuffix(host, ".infini-cloud.net"):
		id = WebDAVProviderInfiniCloud
	case host == "koofr.net" || strings.HasSuffix(host, ".koofr.net") ||
		host == "koofr.eu" || strings.HasSuffix(host, ".koofr.eu"):
		id = WebDAVProviderKoofr
	case host == "yandex.com" || strings.HasSuffix(host, ".yandex.com") ||
		host == "yandex.ru" || strings.HasSuffix(host, ".yandex.ru"):
		id = WebDAVProviderYandex
	case host == "pcloud.com" || strings.HasSuffix(host, ".pcloud.com"):
		id = WebDAVProviderPCloud
	case host == "box.com" || strings.HasSuffix(host, ".box.com"):
		id = WebDAVProviderBox
	case strings.Contains(host, "owncloud") || strings.Contains(p, "owncloud"):
		id = WebDAVProviderOwnCloud
	case strings.Contains(host, "nextcloud") || strings.Contains(p, "nextcloud") ||
		strings.Contains(p, "/remote.php/dav/") || strings.Contains(p, "/remote.php/webdav"):
		id = WebDAVProviderNextcloud
	case strings.Contains(host, "synology.me") || strings.Contains(host, "quickconnect") ||
		strings.Contains(host, "diskstation") || port == "5005" || port == "5006":
		id = WebDAVProviderSynology
	case strings.Contains(host, "alist") || strings.Contains(host, "openlist") ||
		(port == "5244" && (p == "/dav" || strings.HasPrefix(p, "/dav/"))):
		id = WebDAVProviderAList
	}

	if prov, ok := WebDAVProviderByID(id); ok {
		return prov
	}
	return custom
}

var webdavPlaceholderTokens = []string{
	"<节点>", "<用户名>", "<node>", "<server>", "<username>", "<user>",
}

// NormalizeWebDAVURL validates and normalizes a WebDAV root URL, auto-completing
// missing /dav/ mount roots for known mainstream providers such as InfiniCLOUD,
// Jianguoyun, Koofr, and Box.
func NormalizeWebDAVURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", ErrWebDAVEmptyURL
	}
	lower := strings.ToLower(u)
	for _, tok := range webdavPlaceholderTokens {
		if strings.Contains(lower, strings.ToLower(tok)) {
			return "", ErrWebDAVPlaceholderURL
		}
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", ErrWebDAVInvalidURL
	}

	host := strings.ToLower(parsed.Hostname())
	p := parsed.Path

	if (host == "infini-cloud.net" || host == "www.infini-cloud.net" || host == "my.infini-cloud.net") &&
		!strings.HasPrefix(strings.ToLower(p), "/dav") {
		return "", ErrWebDAVInfiniCloudPortalURL
	}

	switch {
	case strings.HasSuffix(host, ".teracloud.jp"):
		if p == "" || p == "/" {
			parsed.Path = "/dav/"
		}
	case host == "dav.jianguoyun.com":
		if p == "" || p == "/" {
			parsed.Path = "/dav/"
		}
	case host == "dav.box.com":
		if p == "" || p == "/" {
			parsed.Path = "/dav/"
		}
	case host == "app.koofr.net":
		lp := strings.ToLower(strings.TrimSuffix(p, "/"))
		if lp == "" || lp == "/dav" {
			parsed.Path = "/dav/Koofr/"
		}
	}

	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	parsed.RawPath = ""
	return parsed.String(), nil
}

// NewWebDAVClient creates a WebDAVClient pre-configured with provider-aware
// compatibility defaults (for example, skipping PROPFIND Depth: infinity for
// InfiniCLOUD, Nextcloud, ownCloud, Jianguoyun, Koofr, Synology, AList, Yandex,
// pCloud, and Box).
func NewWebDAVClient(rootURL, username, password string) *WebDAVClient {
	prov := DetectWebDAVProvider(rootURL)
	return &WebDAVClient{
		RootURL:              rootURL,
		Username:             username,
		Password:             password,
		DisableDepthInfinity: prov.DisableDepthInfinity,
		depthNoInfinity:      &atomic.Bool{},
		digest:               &webdavDigestState{},
	}
}
