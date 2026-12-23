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
const maxUnpacked = 256 << 20

// same 回報兩份檔案的內容是不是相同。試算表與簡報是壓縮檔，Google 每次匯出時寫的時間不同，
// 圖片也會重新編號，所以比的是裡面每一個檔案的內容，圖片用內容代替編號。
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

var mediaRef = regexp.MustCompile(`media/[^"/]+`)

// contents 列出一個 Office 檔案裡有什麼：每個檔案是「名稱與內容的雜湊」，圖片只有內容的雜湊；
// 引用圖片的地方（.rels）換成那張圖片的雜湊，圖片互換位置才看得出來。
func contents(raw []byte) ([]string, bool) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, false
	}
	left := int64(maxUnpacked)
	read := func(f *zip.File, w io.Writer) bool {
		r, err := f.Open()
		if err != nil {
			return false
		}
		defer r.Close()
		n, err := io.Copy(w, io.LimitReader(r, left+1))
		left -= n
		return err == nil && left >= 0
	}
	media := map[string]string{} // media/檔名 → 內容的雜湊
	var out []string
	for _, f := range z.File {
		if path.Base(path.Dir(f.Name)) != "media" {
			continue
		}
		h := sha256.New()
		if !read(f, h) {
			return nil, false
		}
		sum := hex.EncodeToString(h.Sum(nil))
		media["media/"+path.Base(f.Name)] = sum
		out = append(out, sum)
	}
	for _, f := range z.File {
		if path.Base(path.Dir(f.Name)) == "media" {
			continue
		}
		h := sha256.New()
		if strings.HasSuffix(f.Name, ".rels") {
			var b bytes.Buffer
			if !read(f, &b) {
				return nil, false
			}
			h.Write(mediaRef.ReplaceAllFunc(b.Bytes(), func(ref []byte) []byte {
				if sum, ok := media[string(ref)]; ok {
					return []byte(sum)
				}
				return ref
			}))
		} else if !read(f, h) {
			return nil, false
		}
		out = append(out, f.Name+" "+hex.EncodeToString(h.Sum(nil)))
	}
	slices.Sort(out)
	return out, true
}
