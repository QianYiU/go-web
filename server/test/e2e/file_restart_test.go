package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/testutil"
)

func TestFileUploadResumesAcrossAPIProcesses(t *testing.T) {
	bin := os.Getenv("GO_WEB_TEST_BIN")
	if bin == "" {
		t.Skip("run make test-e2e to exercise real processes")
	}
	pool := testutil.NewPostgres(t)
	prefix, redis := testutil.ProcessRedis(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	dir := t.TempDir()
	env := []string{
		"DATABASE_URL=" + testutil.PostgresDSN(t, pool), "APP_ENV=production",
		"REDIS_ADDR=" + redis.Addr, "REDIS_PASSWORD=" + redis.Password, "REDIS_PREFIX=" + prefix,
		"REDIS_DB=" + os.Getenv("GO_WEB_TEST_REDIS_DB"), "ASYNQ_REDIS_DB=" + strconv.Itoa(redis.DB),
	}
	cmd := func(name string, options ...string) *exec.Cmd {
		command := exec.CommandContext(ctx, filepath.Join(bin, name))
		command.Dir = dir
		command.Env = append(slices.Clone(env), options...)
		return command
	}
	password := "FileResume9-" + uuid.NewString()
	seed := cmd("seed", "SEED_SUPER_ADMIN_PASSWORD="+password, "SEED_SUPER_ADMIN_EMAIL=admin@example.org")
	if err := seed.Run(); err != nil {
		t.Fatal("seed", err)
	}

	const chunkSize = 7 << 20
	host := "127.0.0.1:" + freePort(t)
	base := "http://" + host
	apiEnv := []string{
		"HTTP_ADDR=" + host, "CORS_ORIGINS=https://console.example.org",
		"JWT_SECRET=" + uuid.NewString(), "JWT_REFRESH_SECRET=" + uuid.NewString(),
		"UPLOAD_DIR=" + filepath.Join(dir, "uploads"), "UPLOAD_CHUNK_SIZE_BYTES=" + strconv.Itoa(chunkSize),
		"UPLOAD_TEMP_DISK_RESERVE_BYTES=0", "SWAGGER_ENABLED=false",
	}
	client := http.Client{Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	first := startProcess(t, &client, cmd("api", apiEnv...), base+"/api/health/readiness")
	defer first()
	assertNoNodeOwner := func() {
		t.Helper()
		var owners int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM snowflake_nodes WHERE owner_token IS NOT NULL").Scan(&owners); err != nil || owners != 0 {
			t.Fatalf("Snowflake node release: %d active owners, %v", owners, err)
		}
	}

	var token string
	request := func(method, path, contentType string, body io.Reader, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, base+path, body)
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: HTTP %d, want %d: %s (%v)", method, path, res.StatusCode, want, data, err)
		}
		return data
	}
	decode := func(data []byte, dst any) {
		t.Helper()
		envelope := struct {
			Success bool `json:"success"`
			Data    any  `json:"data"`
		}{Data: dst}
		if err := json.Unmarshal(data, &envelope); err != nil || !envelope.Success {
			t.Fatalf("invalid response: %s (%v)", data, err)
		}
	}
	postJSON := func(path string, body any, dst any, want int) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		decode(request(http.MethodPost, path, "application/json", bytes.NewReader(data), want), dst)
	}
	var login struct {
		AccessToken string `json:"accessToken"`
	}
	postJSON("/api/auth/login", map[string]string{"username": "super_admin", "password": password}, &login, http.StatusOK)
	token = login.AccessToken
	if token == "" {
		t.Fatal("login returned no access token")
	}

	const fileName = "resume.txt"
	content := append(bytes.Repeat([]byte{'a'}, chunkSize), bytes.Repeat([]byte{'b'}, (5<<20)+27)...)
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	declaration := map[string]any{"fileName": fileName, "fileSize": len(content), "fileHash": digest}
	type uploadState struct {
		NeedUpload bool   `json:"needUpload"`
		UploadID   string `json:"uploadId"`
		ChunkSize  int    `json:"chunkSize"`
		ChunkTotal int    `json:"chunkTotal"`
		Uploaded   []int  `json:"uploadedChunks"`
	}
	var initial uploadState
	postJSON("/api/file/upload/check", declaration, &initial, http.StatusCreated)
	if !initial.NeedUpload || initial.UploadID == "" || initial.ChunkSize != chunkSize || initial.ChunkTotal != 2 || len(initial.Uploaded) != 0 {
		t.Fatalf("unexpected initial upload: %+v", initial)
	}
	sendChunk := func(index int, data []byte) {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writer.WriteField("uploadId", initial.UploadID); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteField("chunkIndex", strconv.Itoa(index)); err != nil {
			t.Fatal(err)
		}
		part, err := writer.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		var saved struct {
			Uploaded   bool `json:"uploaded"`
			ChunkIndex int  `json:"chunkIndex"`
		}
		decode(request(http.MethodPost, "/api/file/upload/chunk", writer.FormDataContentType(), &body, http.StatusCreated), &saved)
		if !saved.Uploaded || saved.ChunkIndex != index {
			t.Fatalf("chunk %d was not confirmed: %+v", index, saved)
		}
	}
	sendChunk(0, content[:chunkSize])

	first()
	assertNoNodeOwner()
	// Recreate the on-disk state after linking a staged chunk but before
	// unlinking its temporary name. No in-memory state survives the restart.
	volume := filepath.Join(dir, "uploads")
	temporary := filepath.Join(volume, "temp-"+uuid.NewString())
	if err := os.Link(filepath.Join(volume, filestore.ChunkName(initial.UploadID, 0)), temporary); err != nil {
		t.Fatal(err)
	}
	client.CloseIdleConnections()
	second := startProcess(t, &client, cmd("api", apiEnv...), base+"/api/health/readiness")
	defer second()

	var resumed uploadState
	declaration["uploadId"] = initial.UploadID
	postJSON("/api/file/upload/check", declaration, &resumed, http.StatusCreated)
	if !resumed.NeedUpload || resumed.UploadID != initial.UploadID || resumed.ChunkSize != chunkSize || resumed.ChunkTotal != 2 || !slices.Equal(resumed.Uploaded, []int{0}) {
		t.Fatalf("upload did not resume at chunk 1: %+v", resumed)
	}
	if _, err := os.Lstat(temporary); !os.IsNotExist(err) {
		t.Fatal("staging link survived progress check", err)
	}
	sendChunk(1, content[chunkSize:])
	var merged struct {
		ID       string `json:"id"`
		FileName string `json:"fileName"`
		FileHash string `json:"fileHash"`
		Size     int    `json:"size"`
		URL      string `json:"url"`
	}
	postJSON("/api/file/upload/merge", map[string]string{"uploadId": initial.UploadID}, &merged, http.StatusCreated)
	if merged.ID == "" || merged.FileName == "" || merged.FileHash != digest || merged.Size != len(content) || merged.URL != "/api/file/download/"+merged.FileName {
		t.Fatalf("unexpected merged file metadata: %+v", merged)
	}
	if downloaded := request(http.MethodGet, merged.URL, "", nil, http.StatusOK); !bytes.Equal(downloaded, content) {
		t.Fatal("downloaded bytes differ from the original upload")
	}
	t.Run("slow download", func(t *testing.T) {
		target, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		proxy := httptest.NewServer(httputil.NewSingleHostReverseProxy(target))
		t.Cleanup(proxy.Close)
		for name, endpoint := range map[string]string{"direct": base, "proxy": proxy.URL} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				checkSlowDownload(t, ctx, endpoint+merged.URL, token, len(content), digest)
			})
		}
	})
	second()
	assertNoNodeOwner()
}

// Read at 256 KiB/s so a complete transfer exceeds the API's 30s write timeout.
func checkSlowDownload(t *testing.T, ctx context.Context, endpoint, token string, size int, digest string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 90 * time.Second}
	defer client.CloseIdleConnections()
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength != int64(size) {
		t.Fatalf("status %d, length %d", res.StatusCode, res.ContentLength)
	}
	hash := sha256.New()
	total := 0
	buf := make([]byte, 32<<10)
	for {
		n, err := res.Body.Read(buf)
		hash.Write(buf[:n])
		total += n
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("interrupted at %d/%d bytes: %v", total, size, err)
		}
		time.Sleep(time.Until(start.Add(time.Duration(total) * time.Second / (256 << 10))))
	}
	if total != size || hex.EncodeToString(hash.Sum(nil)) != digest || time.Since(start) <= 30*time.Second {
		t.Fatalf("bad download: %d bytes, sha256=%x, elapsed=%s", total, hash.Sum(nil), time.Since(start))
	}
}
