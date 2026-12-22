package larkabee

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// limen 的 /uploads 按**扩展名**放行，不看内容。2026-09-23 逐个实测：
//   放行 .png .jpg .jpeg .gif .webp .txt .md .csv .html .pdf
//   422  .bmp .tiff .heic .avif .svg，以及没有扩展名
// 老实现认不出魔数就一律安上 ".png"，于是 HEIC 的字节顶着 .png 的名字被 limen 收下，
// 模型拿到手解不开——用户看到的是「识别不了这张图」；而以 .heic 原名走 file 通路的，
// 直接 422 把整轮打挂成「Abee 这次处理失败了」。这组用例钉住两头。

type fakeResourceGetter struct {
	data     []byte
	fileName string
}

func (f *fakeResourceGetter) Get(_ context.Context, _ *larkim.GetMessageResourceReq, _ ...larkcore.RequestOptionFunc) (*larkim.GetMessageResourceResp, error) {
	resp := &larkim.GetMessageResourceResp{
		ApiResp:  &larkcore.ApiResp{StatusCode: 200},
		File:     io.NopCloser(bytes.NewReader(f.data)),
		FileName: f.fileName,
	}
	resp.Code = 0
	return resp, nil
}

func fetch(t *testing.T, data []byte, fileName string, att LarkAttachment) (UploadFile, error) {
	t.Helper()
	lookup := &sdkLarkResourceLookup{resources: &fakeResourceGetter{data: data, fileName: fileName}}
	return lookup.GetMessageResource(context.Background(), "om_1", att)
}

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
	jpgBytes  = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 16)...)
	gifBytes  = append([]byte("GIF89a"), make([]byte, 16)...)
	webpBytes = append(append([]byte("RIFF\x00\x00\x00\x00"), []byte("WEBP")...), make([]byte, 8)...)
	heicBytes = append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 16)...)
	bmpBytes  = append([]byte("BM"), make([]byte, 32)...)
	tiffBytes = append([]byte("II*\x00"), make([]byte, 32)...)
)

func TestImageNamedByContentNotByClaim(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"png", pngBytes, ".png"},
		{"jpg", jpgBytes, ".jpg"},
		{"gif", gifBytes, ".gif"},
		{"webp", webpBytes, ".webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// 故意给一个与内容对不上的文件名：以内容为准。
			file, err := fetch(t, tc.data, "user-said.heic", LarkAttachment{Type: "image", Key: "img_v3_abcdefgh"})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.HasSuffix(file.Name, tc.want) {
				t.Fatalf("name = %q, want suffix %q", file.Name, tc.want)
			}
			if !uploadableExtensions[tc.want] {
				t.Fatalf("%s 不在 limen 白名单里，用例本身写错了", tc.want)
			}
		})
	}
}

func TestUnsupportedImageIsRefusedWithReasonNotRenamedToPNG(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"heic", heicBytes, "HEIC"},
		{"bmp", bmpBytes, "BMP"},
		{"tiff", tiffBytes, "TIFF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fetch(t, tc.data, "", LarkAttachment{Type: "image", Key: "img_v3_abcdefgh"})
			if err == nil {
				t.Fatal("认不出的图片被放行了——老实现会把它改名成 .png 送进 limen，模型解不开")
			}
			if !errors.Is(err, ErrUnsupportedAttachment) {
				t.Fatalf("error = %v, want ErrUnsupportedAttachment", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("原因里没说清是什么格式: %v", err)
			}
			if !strings.Contains(err.Error(), "PNG") {
				t.Fatalf("原因里没告诉用户该换成什么: %v", err)
			}
		})
	}
}

func TestFileAttachmentWithExtensionLimenRejectsIsStoppedEarly(t *testing.T) {
	// 群里把 iPhone 照片当「文件」发：文件名是 .HEIC，limen 会 422，整轮被打挂。
	// 现在在下载这一层就拦下并说明原因，不去换一个 422 回来。
	_, err := fetch(t, heicBytes, "", LarkAttachment{Type: "file", Key: "file_v3_x", Name: "IMG_8057.HEIC"})
	if !errors.Is(err, ErrUnsupportedAttachment) {
		t.Fatalf("error = %v, want ErrUnsupportedAttachment", err)
	}
	if !strings.Contains(err.Error(), "IMG_8057.HEIC") {
		t.Fatalf("原因里没点名是哪个文件: %v", err)
	}
}

func TestFileAttachmentWithAllowedExtensionPasses(t *testing.T) {
	for _, name := range []string{"bug清单.csv", "报告.html", "说明.md", "表.xlsx", "手册.pdf"} {
		file, err := fetch(t, []byte("whatever"), "", LarkAttachment{Type: "file", Key: "file_v3_x", Name: name})
		if err != nil {
			t.Fatalf("%s 被误拦: %v", name, err)
		}
		if file.Name != name {
			t.Fatalf("文件名被改了: %q", file.Name)
		}
	}
}

func TestAttachmentWithoutExtensionIsRefused(t *testing.T) {
	// limen 对没有扩展名的直接 422（"文件类型不允许: x (扩展名 )"）。
	_, err := fetch(t, []byte("whatever"), "", LarkAttachment{Type: "file", Key: "file_v3_x", Name: "README"})
	if !errors.Is(err, ErrUnsupportedAttachment) {
		t.Fatalf("error = %v, want ErrUnsupportedAttachment", err)
	}
}

func TestOversizedAttachmentIsRefusedWithSizeReason(t *testing.T) {
	// 2026-09-23 群里发了 23 MB 的 PNG：以前只报 "exceeds bytes" 被当普通失败，模型猜成格式问题。
	data := make([]byte, maxAttachmentBytes+1)
	copy(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_, err := fetch(t, data, "big.png", LarkAttachment{Key: "k", Type: "image", Name: "big.png"})
	if !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("error = %v, want ErrAttachmentTooLarge", err)
	}
	reason, ok := userFacingAttachmentIssue(err)
	if !ok || !strings.Contains(reason, "big.png") || !strings.Contains(reason, "20 MB") {
		t.Fatalf("reason = %q ok=%v, want user-facing reason naming the file and the 20 MB cap", reason, ok)
	}
	if _, ok := userFacingAttachmentIssue(errors.New("get Lark message resource: timeout")); ok {
		t.Fatal("a transport error must not be surfaced to the user as an attachment issue")
	}
}
