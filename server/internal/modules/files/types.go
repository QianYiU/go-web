package files

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type record struct {
	ID           string      `json:"id"`
	OriginalName string      `json:"originalName"`
	FileName     string      `json:"fileName"`
	FileHash     pgtype.Text `json:"fileHash"`
	MimeType     string      `json:"mimeType"`
	Size         int32       `json:"size"`
	URL          string      `json:"url"`
	UploadBy     *string     `json:"uploadBy"`
	CreatedAt    string      `json:"createdAt"`
}

func response(f db.File) record {
	var owner *string
	if f.UploadBy.Valid {
		v := strconv.FormatInt(f.UploadBy.Int64, 10)
		owner = &v
	}
	return record{
		ID: strconv.FormatInt(f.ID, 10), OriginalName: f.OriginalName, FileName: f.FileName, FileHash: f.FileHash,
		MimeType: f.MimeType, Size: f.Size, URL: f.Url, UploadBy: owner, CreatedAt: httpx.ISO(f.CreatedAt.Time),
	}
}

type checkResult struct {
	NeedUpload bool    `json:"needUpload"`
	UploadID   string  `json:"uploadId,omitempty"`
	ChunkSize  int32   `json:"chunkSize,omitempty"`
	ChunkTotal int32   `json:"chunkTotal,omitempty"`
	ExpiresAt  string  `json:"expiresAt,omitempty"`
	URL        string  `json:"url,omitempty"`
	Uploaded   []int32 `json:"uploadedChunks"`
	File       *record `json:"file,omitempty"`
}

func reused(f db.File, id string) checkResult {
	r := response(f)
	return checkResult{UploadID: id, URL: f.Url, Uploaded: []int32{}, File: &r}
}

type declaration struct {
	name, hash string
	size       int32
	id         pgtype.UUID
}

func (d declaration) matches(u db.FileUpload) bool {
	return d.name == u.FileName && d.hash == u.FileHash && d.size == u.FileSize
}

func chunkBytes(u db.FileUpload, i int32) int32 {
	return min(u.ChunkSize, u.FileSize-i*u.ChunkSize)
}

// Keep MIME choices deterministic across Alpine and development hosts.
var mimeTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
	".mp4": "video/mp4", ".webm": "video/webm", ".avi": "video/x-msvideo", ".mov": "video/quicktime", ".mkv": "video/x-matroska",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".flac": "audio/flac", ".pdf": "application/pdf", ".doc": "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".xls": "application/vnd.ms-excel", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".zip": "application/zip", ".rar": "application/x-rar-compressed", ".7z": "application/x-7z-compressed", ".tar": "application/x-tar", ".gz": "application/gzip",
	".txt": "text/plain", ".csv": "text/csv", ".json": "application/json", ".xml": "application/xml", ".html": "text/html",
}

func mimeType(name string) string {
	if value := mimeTypes[strings.ToLower(filepath.Ext(name))]; value != "" {
		return value
	}
	return "application/octet-stream"
}
