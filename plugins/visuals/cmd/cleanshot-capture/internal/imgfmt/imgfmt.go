// Package imgfmt は撮影物を --out の拡張子が指す形式で読み出す。
//
// 静止画は PNG と JPEG を相互に変換し、録画は変換しない。撮り方
// (screencapture / CleanShot) にも、出力先への書き込みにも依存しない。
package imgfmt

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Format は静止画の出力形式。値は screencapture の -t が受け付ける名前。
type Format string

const (
	PNG  Format = "png"
	JPEG Format = "jpg"
)

// jpegQuality は PNG から JPEG へ変換するときの品質。
const jpegQuality = 90

// ForPath は出力先の拡張子から静止画の形式を決める。
// 拡張子が無いときは screencapture と CleanShot の既定に合わせて PNG とする。
func ForPath(path string) (Format, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".png", "":
		return PNG, nil
	case ".jpg", ".jpeg":
		return JPEG, nil
	default:
		return "", fmt.Errorf(
			"静止画の出力先にできない拡張子です (%s): --out には .png か .jpg を指定してください", ext)
	}
}

// ReadAs は src の画像を dst の拡張子が指す形式で返す。dst には触らない。
//
// CleanShot が書き出す形式は本体の screenshotFormat 設定で決まり、URL scheme から
// 指定できない。--out の拡張子を要求された形式とみなし、食い違うときだけ変換する。
// 形式が一致していればバイト列をそのまま渡し、無駄な再エンコードをしない。
func ReadAs(src, dst string) ([]byte, error) {
	want, err := ForPath(dst)
	if err != nil {
		return nil, err
	}
	data, err := readSource(src)
	if err != nil {
		return nil, err
	}
	// 形式は拡張子ではなく中身で判定する。CleanShot は @2x.jpg のような名前を付けるが、
	// 名前と実体が食い違っていても正しく変換できるようにするため。
	img, decoded, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("キャプチャファイルを画像として読めません (%s): %w", src, err)
	}
	if decodedFormat(decoded) == want {
		return data, nil
	}
	var buf bytes.Buffer
	if err := encodeImage(&buf, img, want); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodedFormat は image.Decode が返す形式名を Format へ写す。
// image/jpeg は "jpeg" を名乗るが、screencapture の -t は "jpg" を取る。
func decodedFormat(decoded string) Format {
	if decoded == "jpeg" {
		return JPEG
	}
	return Format(decoded)
}

// encodeImage は img を format で書き出す。
func encodeImage(w io.Writer, img image.Image, format Format) error {
	if format == JPEG {
		if err := jpeg.Encode(w, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return fmt.Errorf("JPEG に変換できません: %w", err)
		}
		return nil
	}
	if err := png.Encode(w, to8Bit(img)); err != nil {
		return fmt.Errorf("PNG に変換できません: %w", err)
	}
	return nil
}

// to8Bit は YCbCr の画像を 8bit RGBA へ写す。
//
// JPEG のデコード結果は YCbCr で、png.Encode はこれを 16bit RGB として書く。
// 元が 8bit なので階調は増えず、ファイルサイズだけが倍になる。
func to8Bit(img image.Image) image.Image {
	if _, ok := img.(*image.YCbCr); !ok {
		return img
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, img.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba
}

// ReadRecording は dst へ書く録画ファイルの中身を返す。dst には触らない。
//
// 静止画と違い mp4 と gif は相互に変換できない。どちらになるかは CleanShot の録画
// ツール UI の設定で決まるため、--out の拡張子と食い違ったらエラーにする。撮り直しは
// ユーザーの操作と時間を要するので、録画の実体がどこに残っているかを必ず伝える。
func ReadRecording(src, dst string) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(src), filepath.Ext(dst)) {
		return nil, fmt.Errorf(
			"録画の形式を変換できません: CleanShot は %s を書き出しましたが --out は %s です。"+
				"録画はこの場所に残っています: %s",
			filepath.Ext(src), filepath.Ext(dst), src)
	}
	return readSource(src)
}

// readSource は CleanShot が書いたファイルを読む。
func readSource(src string) ([]byte, error) {
	data, err := os.ReadFile(src) // #nosec G304 -- src は CleanShot の履歴が返したパス
	if err != nil {
		return nil, fmt.Errorf("キャプチャファイルを読めません (%s): %w", src, err)
	}
	return data, nil
}
