package httpinfra

import (
	"mime/multipart"
	"net/textproto"
	"strings"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// buildBody は送る本文と Content-Type を作る。成功したら、呼び出し側が本文の release を呼ぶ。
func (c *Client) buildBody(b *domain.Body) (body *requestBody, contentType string, err error) {
	body = newRequestBody()
	defer func() {
		if err != nil {
			body.release()
			body = nil
		}
	}()
	var text string
	switch b.Type {
	case domain.BodyNone:
		return body, "", nil
	case domain.BodyJSON:
		text, contentType = b.JSON, "application/json"
	case domain.BodyText:
		text, contentType = b.Text, "text/plain"
	case domain.BodyURLEncoded:
		text, contentType = domain.EncodePairs(b.URLEncoded), "application/x-www-form-urlencoded"
	case domain.BodyForm:
		contentType, err = c.writeForm(body, b.Form)
		return body, contentType, err
	case domain.BodyFile:
		if b.File == "" {
			return body, "", nil
		}
		f, openErr := newSendFile(c.open, b.File, "")
		if openErr != nil {
			return body, "", openErr
		}
		body.appendFile(f)
		return body, domain.FileContentType(b.File), nil
	}
	_, err = body.Write([]byte(text))
	return body, contentType, err
}

// writeForm は rows を multipart/form-data として body に書き、boundary を含む Content-Type を返す。
func (c *Client) writeForm(body *requestBody, rows []domain.FormRow) (string, error) {
	mw := multipart.NewWriter(body)
	for i := range rows {
		r := &rows[i]
		// ファイルを選んでいない行は、まだ書きかけなので送らない。
		if !r.Enabled || r.Key == "" || (r.Kind == domain.FormFile && r.File == "") {
			continue
		}
		if err := c.writeRow(mw, body, r); err != nil {
			return "", err
		}
	}
	return mw.FormDataContentType(), mw.Close()
}

func (c *Client) writeRow(mw *multipart.Writer, body *requestBody, r *domain.FormRow) error {
	disposition := `form-data; name="` + escapeQuotes(r.Key) + `"`
	contentType := ""
	var file *sendFile
	switch r.Kind {
	case domain.FormFile:
		var err error
		if file, err = newSendFile(c.open, r.File, r.Key); err != nil {
			return err
		}
		disposition += `; filename="` + escapeQuotes(file.name) + `"`
		contentType = domain.FileContentType(r.File)
	case domain.FormJSON:
		contentType = "application/json"
	case domain.FormText:
	}
	if r.ContentType != "" {
		contentType = r.ContentType
	}
	// multipart.CreateFormFile は Content-Type を application/octet-stream に固定するので使わない。
	h := textproto.MIMEHeader{"Content-Disposition": {disposition}}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, err := mw.CreatePart(h)
	if file != nil {
		body.appendFile(file) // 失敗しても、body の release で閉じる。
		return err
	}
	if err != nil {
		return err
	}
	_, err = part.Write([]byte(r.Value))
	return err
}

// escapeQuotes は Content-Disposition の値をエスケープする。%q は日本語のファイル名まで \u にするので使わない。
func escapeQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "%0D", "\n", "%0A").Replace(s)
}
