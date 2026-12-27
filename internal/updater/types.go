package updater

import (
	"strconv"
	"strings"
	"time"
)

type State string

const (
	StateIdle        State = "idle"
	StateChecking    State = "checking"
	StateUpToDate    State = "up_to_date"
	StateAvailable   State = "available"
	StateDownloading State = "downloading"
	StateVerifying   State = "verifying"
	StateApplying    State = "applying"
	StateRestarting  State = "restarting"
	StateError       State = "error"
)

type HeaderKey string

const (
	HeaderAccept      HeaderKey = "Accept"
	HeaderUserAgent   HeaderKey = "User-Agent"
	HeaderIfNoneMatch HeaderKey = "If-None-Match"
	HeaderETag        HeaderKey = "ETag"
)

type HeaderVal string

const (
	AcceptGitHub    HeaderVal = "application/vnd.github+json"
	UserAgentPrefix HeaderVal = "antigravity-dashboard/"
)

type Limit int64

const (
	MaxReleaseBytes   Limit = 2 << 20
	MaxChecksumsBytes Limit = 256 << 10
	MaxArchiveBytes   Limit = 128 << 20
	MaxRedirects      Limit = 10
	MaxProgress       Limit = 100
	CopyBufBytes      Limit = 32 << 10
	ShaHexLen         Limit = 64
)

type Delay time.Duration

const (
	StartupDelay    = Delay(15 * time.Second)
	IdleTimeout     = Delay(10 * time.Second)
	TLSTimeout      = Delay(10 * time.Second)
	CheckTimeout    = Delay(20 * time.Second)
	DownloadTimeout = Delay(5 * time.Minute)
	RestartDelay    = Delay(450 * time.Millisecond)
)

type FileTag string

const (
	ChecksumsFile FileTag = "SHA256SUMS.txt"
	WinBin        FileTag = "antigravity-dashboard.exe"
	UnixBin       FileTag = "antigravity-dashboard"
	AssetPrefix   FileTag = "antigravity-dashboard-"
	ZipExt        FileTag = ".zip"
	TarGzExt      FileTag = ".tar.gz"
	OldSuffix     FileTag = ".old"
	NewSuffix     FileTag = ".new"
	TmpPrefix     FileTag = "ag-update-"
	WinOS         FileTag = "windows"
	BinDir        FileTag = "bin"
)

type PathMark string

const (
	PathSlash     PathMark = "/"
	PathBackslash PathMark = "\\"
	PathParent    PathMark = ".."
	PathColon     PathMark = ":"
	PathNull      PathMark = "\x00"
	PrefixVLower  PathMark = "v"
	PrefixVUpper  PathMark = "V"
	PreDash       PathMark = "-"
	BuildPlus     PathMark = "+"
	DotSep        PathMark = "."
	StarMark      PathMark = "*"
)

type ErrText string

const (
	ErrBadHost     ErrText = "更新地址不在允许的官方域名列表中"
	ErrCheckFail   ErrText = "检查更新失败，请稍后重试"
	ErrRateLimit   ErrText = "GitHub 接口请求受限，请稍后再试"
	ErrNoRelease   ErrText = "未找到可用的正式发布版本"
	ErrBadVersion  ErrText = "发布版本号格式无效"
	ErrNoAsset     ErrText = "当前平台暂无匹配的发布包"
	ErrNoChecksum  ErrText = "当前发布缺少 SHA256SUMS.txt 校验文件"
	ErrApplyBusy   ErrText = "更新任务正在进行中"
	ErrNotReady    ErrText = "当前不满足自动更新条件"
	ErrDownload    ErrText = "下载更新包失败"
	ErrHashFail    ErrText = "更新包 SHA-256 校验失败，已中止安装"
	ErrArchiveFail ErrText = "更新包校验或解压失败"
	ErrReplaceFail ErrText = "替换程序文件失败，请检查文件权限"
	ErrRestartFail ErrText = "启动新版本进程失败，请手动重新启动"
)

// Status holds the sanitized, JSON-safe snapshot exposed by /__dashboard/update.
// It never contains local filesystem paths or secret values.
type Status struct {
	CurrentVersion      string
	LatestVersion       string
	HasUpdate           bool
	IsDev               bool
	CanSelfUpdate       bool
	BakedPrivateWarning bool
	ReleaseURL          string
	ReleaseNotes        string
	PublishedAt         string
	AssetName           string
	AssetSize           int64
	State               State
	Progress            int
	Error               string
	CheckedAt           string
	UpdateEnabled       bool
	UpdateRepo          string
}

// SemVer represents a parsed MAJOR.MINOR.PATCH version.
type SemVer struct {
	Major int
	Minor int
	Patch int
	Pre   string
}

// ParseSemVer strictly parses vMAJOR.MINOR.PATCH (with optional leading v and optional -prerelease/+build).
func ParseSemVer(raw string) (SemVer, bool) {
	var (
		s = strings.TrimSpace(raw)
	)
	if strings.HasPrefix(s, string(PrefixVLower)) || strings.HasPrefix(s, string(PrefixVUpper)) {
		s = s[1:]
	}
	if idx := strings.Index(s, string(BuildPlus)); idx >= 0 {
		s = s[:idx]
	}
	var (
		pre string
	)
	if idx := strings.Index(s, string(PreDash)); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	var (
		parts = strings.Split(s, string(DotSep))
	)
	if len(parts) != 3 {
		return SemVer{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return SemVer{}, false
	}
	return SemVer{Major: maj, Minor: min, Patch: pat, Pre: pre}, true
}

// Compare returns 1 if v > other, -1 if v < other, 0 if equal.
func (v SemVer) Compare(other SemVer) int {
	if v.Major != other.Major {
		if v.Major > other.Major {
			return 1
		}
		return -1
	}
	if v.Minor != other.Minor {
		if v.Minor > other.Minor {
			return 1
		}
		return -1
	}
	if v.Patch != other.Patch {
		if v.Patch > other.Patch {
			return 1
		}
		return -1
	}
	if v.Pre == other.Pre {
		return 0
	}
	if v.Pre == "" {
		return 1
	}
	if other.Pre == "" {
		return -1
	}
	if v.Pre > other.Pre {
		return 1
	}
	return -1
}
