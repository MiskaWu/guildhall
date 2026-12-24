package gdocs

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// maxUnpacked 是比對時最多解開多少；超過就當作內容不同，多存一版，不會少存。
const maxUnpacked = 64 << 20

// same 回報兩份檔案的內容是不是相同。試算表與簡報是壓縮檔，Google 每次匯出時寫的時間不同，
// 圖片、字串與樣式也會重新編號，所以比的是裡面每一個檔案的內容，編號換成它指到的東西。
// 只改了底色、數字格式這類看得出來的，算不同。讀不懂的也算不同：寧可多存一版，不能少存。
func same(nameA string, a []byte, nameB string, b []byte) bool {
	if path.Ext(nameA) != path.Ext(nameB) {
		return false
	}
	if bytes.Equal(a, b) {
		return true
	}
	if ext := path.Ext(nameA); ext != ".xlsx" && ext != ".pptx" {
		return false
	}
	x, okA := contents(a)
	y, okB := contents(b)
	return okA && okB && slices.Equal(x, y)
}

var (
	mediaRef = regexp.MustCompile(`media/[^"/]+`)
	numbered = regexp.MustCompile(`^xl/(worksheets|tables)/[^/]+\.xml$`) // 裡面有字串或樣式編號的檔案
)

const (
	sharedStringsPart = "xl/sharedStrings.xml"
	stylesPart        = "xl/styles.xml"
)

// contents 列出一個 Office 檔案裡有什麼：每個檔案是「名稱與內容的雜湊」，圖片只有內容的雜湊；
// 引用圖片的地方（.rels）換成那張圖片的雜湊，圖片互換位置才看得出來。
func contents(raw []byte) ([]string, bool) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, false
	}
	left := int64(maxUnpacked)
	read := func(f *zip.File) ([]byte, bool) {
		r, err := f.Open()
		if err != nil {
			return nil, false
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, left+1))
		left -= int64(len(b))
		return b, err == nil && left >= 0
	}
	media := map[string]string{} // media/檔名 → 內容的雜湊
	var out []string
	var tables [2]io.Reader // 字串、樣式
	for _, f := range z.File {
		picture := path.Base(path.Dir(f.Name)) == "media"
		if !picture && f.Name != sharedStringsPart && f.Name != stylesPart {
			continue
		}
		b, ok := read(f)
		if !ok {
			return nil, false
		}
		switch {
		case picture:
			media["media/"+path.Base(f.Name)] = hash(b)
			out = append(out, hash(b))
		case f.Name == sharedStringsPart:
			tables[0] = bytes.NewReader(b)
		default:
			tables[1] = bytes.NewReader(b)
		}
	}
	refs, ok := newBook(tables[0], tables[1])
	if !ok {
		return nil, false
	}
	out = append(out, stylesPart+" "+refs.rest)
	for _, f := range z.File {
		if path.Base(path.Dir(f.Name)) == "media" || f.Name == sharedStringsPart || f.Name == stylesPart {
			continue
		}
		b, ok := read(f)
		if !ok {
			return nil, false
		}
		sum := ""
		switch {
		case numbered.MatchString(f.Name):
			h := sha256.New()
			if !refs.plain(bytes.NewReader(b), h) {
				return nil, false
			}
			sum = hex.EncodeToString(h.Sum(nil))
		case strings.HasSuffix(f.Name, ".rels"):
			sum = hash(mediaRef.ReplaceAllFunc(b, func(ref []byte) []byte {
				if sum, ok := media[string(ref)]; ok {
					return []byte(sum)
				}
				return ref
			}))
		default:
			sum = hash(b)
		}
		out = append(out, f.Name+" "+sum)
	}
	slices.Sort(out)
	return out, true
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
