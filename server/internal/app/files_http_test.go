package app_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

func (a *liveAPI) sendFile(path, name string, data []byte, fields map[string]string, want int) any {
	a.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err = part.Write(data); err != nil {
		a.t.Fatal(err)
	}
	for k, v := range fields {
		if err = w.WriteField(k, v); err != nil {
			a.t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		a.t.Fatal(err)
	}
	return a.request("POST /file/upload"+path, "", b.String(), w.FormDataContentType(), want)
}

func (a *liveAPI) files() {
	t := a.t
	t.Helper()
	a.ok("GET /file", "", "")
	avatar, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	uploaded := a.sendFile("", "头像.png", avatar, nil, 201).(map[string]any)
	name := uploaded["fileName"].(string)
	path := "/api/file/download/" + name
	if uploaded["url"] != path || uploaded["path"] != nil || uploaded["fileHash"] != fmt.Sprintf("%x", sha256.Sum256(avatar)) {
		t.Fatal("invalid private file metadata")
	}
	a.ok("PUT /auth/me", "", jsonBody(map[string]string{"avatar": path}))
	if profile := a.ok("GET /auth/me", "", "").(map[string]any); profile["avatar"] != path {
		t.Fatal("avatar URL lost")
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", a.base+"/file/download/"+name, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	res, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	route := a.routes["GET /file/download/:fileName"]
	if err != nil || res.StatusCode != route.status || !bytes.Equal(avatar, body) || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Cache-Control") != "private, no-store" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") || res.Header.Get("X-Trace-Id") == "" {
		t.Fatalf("private avatar download: %d, %v", res.StatusCode, err)
	}
	route.hit = true
	a.call("GET /file/download/:fileName", "path%2Foutside", "", 400)
	data := []byte("upload")
	check := fmt.Sprintf(`{"fileName":"a.txt","fileSize":6,"fileHash":"%x"}`, sha256.Sum256(data))
	start := a.ok("POST /file/upload/check", "", check).(map[string]any)
	id := start["uploadId"].(string)
	merge := jsonBody(map[string]string{"uploadId": id})
	a.call("POST /file/upload/merge", "", merge, 400)
	fields := map[string]string{"chunkIndex": "0", "uploadId": id}
	a.sendFile("/chunk", "chunk", data[:1], fields, 400)
	for range 2 {
		a.sendFile("/chunk", "chunk", data, fields, 201)
	}
	a.sendFile("/chunk", "chunk", []byte("change"), fields, 409)
	resume := a.ok("POST /file/upload/check", "", check[:len(check)-1]+","+merge[1:]).(map[string]any)
	if chunks := resume["uploadedChunks"].([]any); len(chunks) != 1 || chunks[0] != float64(0) {
		t.Fatal("invalid resume position")
	}
	f := a.ok("POST /file/upload/merge", "", merge).(map[string]any)
	retry := a.ok("POST /file/upload/merge", "", merge).(map[string]any)
	reused := a.ok("POST /file/upload/check", "", check).(map[string]any)
	if retry["id"] != f["id"] || reused["file"].(map[string]any)["id"] != f["id"] || reused["needUpload"] != false {
		t.Fatal("merge or hash reuse mismatch")
	}
	page := a.ok("GET /file/page?pageSize=1", "", "").(map[string]any)
	if page["total"] != float64(2) || page["totalPages"] != float64(2) || page["list"].([]any)[0].(map[string]any)["id"] != f["id"] {
		t.Fatal("private file pagination mismatch")
	}
	for _, item := range []map[string]any{uploaded, f} {
		a.ok("DELETE /file/:id", item["id"].(string), "")
		a.call("GET /file/download/:fileName", item["fileName"].(string), "", 404)
	}
}
