package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	uploadRoot    = "/var/www/kitteeplus/uploads"
	maxPostFile   = 10 << 20
	maxAvatarFile = 5 << 20
)

// removeUploadFile удаляет файл по пути из БД (/uploads/...), не выходя за пределы uploadRoot.
func removeUploadFile(path string) error {
	rel := strings.TrimPrefix(path, "/uploads/")
	if rel == path || rel == "" {
		return nil
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil
	}
	full := filepath.Join(uploadRoot, clean)
	rootRel, err := filepath.Rel(uploadRoot, full)
	if err != nil || rootRel == ".." || strings.HasPrefix(rootRel, ".."+string(filepath.Separator)) {
		return nil
	}
	return os.Remove(full)
}

func removeUploadFiles(paths []string) int {
	seen := map[string]bool{}
	removed := 0
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if err := removeUploadFile(p); err == nil {
			removed++
		}
	}
	return removed
}

func randomName() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func imageInfo(path string) (width, height int, err error) {
	out, err := exec.Command("magick", "identify", "-format", "%w %h", path).Output()
	if err != nil {
		return 0, 0, err
	}
	parts := strings.Fields(strings.TrimSpace(string(out)))
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("unexpected identify output: %q", out)
	}
	width, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, err
	}
	height, err = strconv.Atoi(parts[1])
	return width, height, nil
}

// saveUpload stores an uploaded image as WebP and returns its web paths and size.
func saveUpload(r *http.Request, maxBytes int, kind string) (path, thumb string, width, height int, err error) {
	if err = r.ParseMultipartForm(32 << 20); err != nil {
		return "", "", 0, 0, fmt.Errorf("invalid multipart body")
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("file field is required")
	}
	defer file.Close()
	if header.Size > int64(maxBytes) {
		return "", "", 0, 0, fmt.Errorf("file is too large")
	}

	tmp, err := os.CreateTemp("/tmp", "kittee-upload-*")
	if err != nil {
		return "", "", 0, 0, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err = io.Copy(tmp, io.LimitReader(file, int64(maxBytes))); err != nil {
		tmp.Close()
		return "", "", 0, 0, err
	}
	tmp.Close()

	formatOut, err := exec.Command("magick", "identify", "-format", "%m", tmpPath).Output()
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("not a valid image")
	}
	format := strings.ToUpper(strings.TrimSpace(string(formatOut)))
	switch format {
	case "JPEG", "PNG", "WEBP", "GIF":
	default:
		return "", "", 0, 0, fmt.Errorf("unsupported image type: %s", format)
	}

	name, err := randomName()
	if err != nil {
		return "", "", 0, 0, err
	}
	if kind == "avatar" || kind == "banner" {
		size, dirName := "192x192", "avatars"
		if kind == "banner" {
			size, dirName = "1200x400", "banners"
		}
		dir := filepath.Join(uploadRoot, dirName)
		if err = os.MkdirAll(dir, 0755); err != nil {
			return "", "", 0, 0, err
		}
		outPath := filepath.Join(dir, name+".webp")
		cmd := exec.Command("magick", tmpPath, "-auto-orient", "-strip",
			"-resize", size+"^", "-gravity", "center", "-extent", size,
			"-quality", "70", outPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", 0, 0, fmt.Errorf("image processing failed: %s", out)
		}
		width, height, err = imageInfo(outPath)
		if err != nil {
			return "", "", 0, 0, err
		}
		return "/uploads/" + dirName + "/" + name + ".webp", "", width, height, nil
	}

	outPath := filepath.Join(uploadRoot, name+".webp")
	thumbDir := filepath.Join(uploadRoot, "thumbs")
	if err = os.MkdirAll(thumbDir, 0755); err != nil {
		return "", "", 0, 0, err
	}
	thumbPath := filepath.Join(thumbDir, name+".webp")
	cmd := exec.Command("magick", tmpPath, "-auto-orient", "-strip",
		"-resize", "1280x1280>", "-quality", "68", outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", "", 0, 0, fmt.Errorf("image processing failed: %s", out)
	}
	cmd = exec.Command("magick", outPath, "-resize", "320x320^", "-gravity", "center",
		"-extent", "320x320", "-quality", "65", thumbPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", "", 0, 0, fmt.Errorf("thumbnail failed: %s", out)
	}
	width, height, err = imageInfo(outPath)
	if err != nil {
		return "", "", 0, 0, err
	}
	return "/uploads/" + name + ".webp", "/uploads/thumbs/" + name + ".webp", width, height, nil
}

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	path, thumb, width, height, err := saveUpload(r, maxPostFile, "post")
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	var id int64
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO post_images (post_id, uploader_id, path, thumb_path, mime_type, width, height, size_bytes, position)
		VALUES (NULL, $1, $2, $3, 'image/webp', $4, $5, 0, 0)
		RETURNING id`, userID, path, thumb, width, height).Scan(&id)
	if err != nil {
		log.Printf("upload insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not save upload")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "path": path, "thumb_path": thumb,
		"width": width, "height": height,
	})
}

func (s *server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	path, _, width, height, err := saveUpload(r, maxAvatarFile, "avatar")
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET avatar_url = $1 WHERE id = $2`, path, userID); err != nil {
		log.Printf("avatar update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not save avatar")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"avatar_url": path, "width": width, "height": height,
	})
}

func (s *server) handleBanner(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	path, _, width, height, err := saveUpload(r, maxPostFile, "banner")
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET banner_url = $1 WHERE id = $2`, path, userID); err != nil {
		log.Printf("banner update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not save banner")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"banner_url": path, "width": width, "height": height})
}
