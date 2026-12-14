package projects

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/disk"
	"gorm.io/gorm"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
)

type archiveManifest struct {
	App     string           `json:"app"`
	Version int              `json:"version"`
	Entries []map[string]any `json:"entries"`
	Files   []struct {
		Path, Mime string
		Bytes      int64
		Resource   map[string]string
	} `json:"files"`
}

func (a *Service) inspectArchive(filename string, stored int64) (int64, error) {
	z, e := zip.OpenReader(filename)
	if e != nil {
		return 0, e
	}
	defer z.Close()
	if len(z.File) < 1 || len(z.File) > 10001 {
		return 0, errors.New("invalid entry count")
	}
	entries := map[string]*zip.File{}
	var total int64
	for _, f := range z.File {
		if f.Name != path.Clean(f.Name) || strings.ContainsAny(f.Name, "\\\x00") || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || !f.Mode().IsRegular() {
			return 0, errors.New("invalid archive path")
		}
		if _, ok := entries[f.Name]; ok {
			return 0, errors.New("duplicate entry")
		}
		if f.UncompressedSize64 > uint64(a.cfg.UserBytes) || f.UncompressedSize64 > uint64(a.cfg.UserBytes-total) {
			return 0, errQuota
		}
		total += int64(f.UncompressedSize64)
		entries[f.Name] = f
	}
	mf := entries["works.json"]
	if mf == nil || mf.UncompressedSize64 > 4<<20 {
		return 0, errors.New("invalid manifest")
	}
	r, e := mf.Open()
	if e != nil {
		return 0, e
	}
	b, e := io.ReadAll(io.LimitReader(r, 4<<20+1))
	r.Close()
	if e != nil {
		return 0, e
	}
	var m archiveManifest
	if common.Unmarshal(b, &m) != nil || m.App != "infinite-canvas" || m.Version != 4 || len(m.Entries) != 1 || m.Entries[0]["kind"] != "canvas" || len(m.Files)+1 != len(entries) {
		return 0, errors.New("invalid project archive")
	}
	document, ok := m.Entries[0]["document"].(map[string]any)
	if !ok {
		return 0, errors.New("invalid canvas document")
	}
	if id, ok := document["id"].(string); !ok || id == "" {
		return 0, errors.New("invalid canvas id")
	}
	if _, ok := document["nodes"].([]any); !ok {
		return 0, errors.New("invalid canvas nodes")
	}
	if _, ok := document["connections"].([]any); !ok {
		return 0, errors.New("invalid canvas connections")
	}
	for i, f := range m.Files {
		if f.Path != fmt.Sprintf("files/%d", i) || f.Bytes < 0 {
			return 0, errors.New("invalid file table")
		}
		entry := entries[f.Path]
		if entry == nil || uint64(f.Bytes) != entry.UncompressedSize64 {
			return 0, errors.New("file size mismatch")
		}
		maxBytes := a.cfg.ImageBytes
		if strings.HasPrefix(f.Mime, "video/") {
			maxBytes = a.cfg.VideoBytes
		}
		if f.Bytes > maxBytes {
			return 0, errQuota
		}
		switch f.Resource["collection"] {
		case "images", "media", "plugin-files":
		default:
			return 0, errors.New("invalid resource")
		}
		reader, e := entry.Open()
		if e != nil {
			return 0, e
		}
		n, e := io.Copy(io.Discard, io.LimitReader(reader, f.Bytes+1))
		reader.Close()
		if e != nil || n != f.Bytes {
			return 0, errors.New("corrupt file")
		}
	}
	return max(total, stored), nil
}
func (a *Service) List(c *gin.Context) {
	u := httpx.User(c)
	projects := []database.Project{}
	if a.db.Where("user_id = ?", u.ID).Order("updated_at DESC").Find(&projects).Error != nil {
		httpx.Fail(c, 503, "Storage unavailable")
		return
	}
	httpx.JSON(c, 200, gin.H{"projects": projects, "usedBytes": u.UsedBytes, "limits": Limits(a.cfg)})
}
func (a *Service) Upload(c *gin.Context) {
	select {
	case a.uploadSlots <- struct{}{}:
		defer func() { <-a.uploadSlots }()
	default:
		httpx.Fail(c, 429, "Upload capacity reached; try again later")
		return
	}
	controller := http.NewResponseController(c.Writer)
	_ = controller.SetReadDeadline(time.Now().Add(120 * time.Second))
	defer controller.SetReadDeadline(time.Time{})
	usage, err := disk.Usage(a.cfg.DataDir)
	if err != nil || usage.Free < uint64(a.cfg.MinFree+a.cfg.UserBytes) {
		httpx.Fail(c, 413, "Storage limit reached")
		return
	}
	id := c.Param("id")
	if len(id) < 1 || len(id) > 80 || strings.ContainsAny(id, "/\\\x00") {
		httpx.Fail(c, 400, "Invalid project id")
		return
	}
	u := httpx.User(c)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, a.cfg.UserBytes+(1<<20))
	reader, e := c.Request.MultipartReader()
	if e != nil {
		httpx.Fail(c, 400, "Multipart archive required")
		return
	}
	stage, e := os.CreateTemp(filepath.Join(a.cfg.DataDir, "staging"), "upload-*")
	if e != nil {
		httpx.Fail(c, 503, "Storage unavailable")
		return
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	name := ""
	revision := int64(-1)
	stored := int64(0)
	hasArchive := false
	for {
		part, e := reader.NextPart()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			httpx.Fail(c, 400, "Invalid upload")
			return
		}
		switch part.FormName() {
		case "name":
			b, e := io.ReadAll(io.LimitReader(part, 801))
			if e != nil || len(b) > 800 {
				httpx.Fail(c, 400, "Invalid name")
				return
			}
			name = strings.TrimSpace(string(b))
		case "revision":
			b, e := io.ReadAll(io.LimitReader(part, 30))
			if e != nil {
				httpx.Fail(c, 400, "Invalid revision")
				return
			}
			revision, e = strconv.ParseInt(string(b), 10, 64)
			if e != nil {
				httpx.Fail(c, 400, "Invalid revision")
				return
			}
		case "archive":
			if hasArchive {
				httpx.Fail(c, 400, "Only one archive allowed")
				return
			}
			hasArchive = true
			stored, e = io.Copy(stage, io.LimitReader(part, a.cfg.UserBytes+1))
			if e != nil || stored > a.cfg.UserBytes {
				httpx.Fail(c, 413, "Storage limit reached")
				return
			}
		default:
			httpx.Fail(c, 400, "Unexpected upload field")
			return
		}
		part.Close()
	}
	if !hasArchive || name == "" || utf8.RuneCountInString(name) > 200 || revision < 0 {
		httpx.Fail(c, 400, "Archive, name and revision required")
		return
	}
	if e = stage.Close(); e != nil {
		httpx.Fail(c, 503, "Storage unavailable")
		return
	}
	charged, e := a.inspectArchive(stage.Name(), stored)
	if e != nil {
		if errors.Is(e, errQuota) {
			projectError(c, e)
		} else {
			httpx.Fail(c, 400, "Invalid project archive")
		}
		return
	}
	var saved database.Project
	oldFile := ""
	newFile := common.Digest(common.RandomToken()) + ".zip"
	published := false
	e = a.db.Transaction(func(tx *gorm.DB) error {
		var quota database.StorageQuota
		if e := database.LockForUpdate(tx).First(&quota, 1).Error; e != nil {
			return e
		}
		var owner database.User
		if e := database.LockForUpdate(tx).First(&owner, u.ID).Error; e != nil {
			return e
		}
		var existing database.Project
		find := tx.Where("id = ?", id).First(&existing).Error
		if find != nil && !errors.Is(find, gorm.ErrRecordNotFound) {
			return find
		}
		if find == nil && existing.UserID != u.ID {
			return errMissing
		}
		if find == nil && existing.Revision != revision || errors.Is(find, gorm.ErrRecordNotFound) && revision != 0 {
			return errConflict
		}
		var count int64
		if e := tx.Model(&database.Project{}).Where("user_id = ?", u.ID).Count(&count).Error; e != nil {
			return e
		}
		if find != nil && count >= int64(a.cfg.Projects) {
			return errQuota
		}
		delta := charged - existing.Size
		if owner.UsedBytes+delta > a.cfg.UserBytes || quota.UsedBytes+delta > a.cfg.TotalBytes {
			return errQuota
		}
		usage, e := disk.Usage(a.cfg.DataDir)
		if e != nil {
			return e
		}
		if usage.Free < uint64(a.cfg.MinFree+stored) {
			return errQuota
		}
		destination := filepath.Join(a.cfg.DataDir, "archives", newFile)
		if e = os.Rename(stage.Name(), destination); e != nil {
			return e
		}
		published = true
		saved = database.Project{ID: id, UserID: u.ID, Name: name, Revision: existing.Revision + 1, Size: charged, Filename: newFile}
		oldFile = existing.Filename
		if find != nil {
			if e = tx.Create(&saved).Error; e != nil {
				return e
			}
		} else {
			if e = tx.Model(&existing).Updates(map[string]any{"name": name, "revision": saved.Revision, "size": charged, "filename": newFile}).Error; e != nil {
				return e
			}
			saved.UpdatedAt = existing.UpdatedAt
		}
		if e = tx.Model(&owner).Update("used_bytes", owner.UsedBytes+delta).Error; e != nil {
			return e
		}
		return tx.Model(&quota).Update("used_bytes", quota.UsedBytes+delta).Error
	})
	if e != nil {
		if published {
			_ = os.Remove(filepath.Join(a.cfg.DataDir, "archives", newFile))
		}
		projectError(c, e)
		return
	}
	if oldFile != "" {
		_ = os.Remove(filepath.Join(a.cfg.DataDir, "archives", oldFile))
	}
	httpx.JSON(c, 200, saved)
}
func (a *Service) Download(c *gin.Context) {
	var p database.Project
	if a.db.Where("id = ? AND user_id = ?", c.Param("id"), httpx.User(c).ID).First(&p).Error != nil {
		httpx.Fail(c, 404, "Project not found")
		return
	}
	c.Header("Content-Disposition", "attachment; filename=project.zip")
	c.Header("ETag", strconv.FormatInt(p.Revision, 10))
	c.File(filepath.Join(a.cfg.DataDir, "archives", p.Filename))
}
func (a *Service) Remove(c *gin.Context) {
	rev, e := strconv.ParseInt(strings.Trim(c.GetHeader("If-Match"), "\""), 10, 64)
	if e != nil || rev < 1 {
		httpx.Fail(c, 400, "If-Match revision required")
		return
	}
	u := httpx.User(c)
	filename := ""
	e = a.db.Transaction(func(tx *gorm.DB) error {
		var q database.StorageQuota
		if e := database.LockForUpdate(tx).First(&q, 1).Error; e != nil {
			return e
		}
		var owner database.User
		if e := database.LockForUpdate(tx).First(&owner, u.ID).Error; e != nil {
			return e
		}
		var p database.Project
		if e := tx.Where("id = ? AND user_id = ?", c.Param("id"), u.ID).First(&p).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return errMissing
			}
			return e
		}
		if p.Revision != rev {
			return errConflict
		}
		if e := tx.Delete(&p).Error; e != nil {
			return e
		}
		if e := tx.Model(&owner).Update("used_bytes", max(int64(0), owner.UsedBytes-p.Size)).Error; e != nil {
			return e
		}
		if e := tx.Model(&q).Update("used_bytes", max(int64(0), q.UsedBytes-p.Size)).Error; e != nil {
			return e
		}
		filename = p.Filename
		return nil
	})
	if e != nil {
		projectError(c, e)
		return
	}
	if e = os.Remove(filepath.Join(a.cfg.DataDir, "archives", filename)); e != nil && !errors.Is(e, os.ErrNotExist) {
		httpx.Fail(c, 503, "Project removed; file cleanup pending restart")
		return
	}
	httpx.JSON(c, 200, gin.H{"message": "Project deleted"})
}

func (a *Service) RecoverFiles() error {
	staging, e := os.ReadDir(filepath.Join(a.cfg.DataDir, "staging"))
	if e != nil {
		return e
	}
	for _, entry := range staging {
		if !entry.IsDir() {
			if e = os.Remove(filepath.Join(a.cfg.DataDir, "staging", entry.Name())); e != nil {
				return e
			}
		}
	}
	return a.db.Transaction(func(tx *gorm.DB) error {
		var q database.StorageQuota
		if e := database.LockForUpdate(tx).First(&q, 1).Error; e != nil {
			return e
		}
		var ps []database.Project
		if e := tx.Find(&ps).Error; e != nil {
			return e
		}
		keep := map[string]bool{}
		for _, p := range ps {
			keep[p.Filename] = true
		}
		entries, e := os.ReadDir(filepath.Join(a.cfg.DataDir, "archives"))
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if !entry.IsDir() && !keep[entry.Name()] {
				if e = os.Remove(filepath.Join(a.cfg.DataDir, "archives", entry.Name())); e != nil {
					return e
				}
			}
		}
		return nil
	})
}

var errQuota = errors.New("Storage limit reached")
var errConflict = errors.New("Project changed; reload cloud copy")
var errMissing = errors.New("Project not found")

func projectError(c *gin.Context, e error) {
	switch {
	case errors.Is(e, errQuota):
		httpx.Fail(c, 413, e.Error())
	case errors.Is(e, errConflict):
		httpx.Fail(c, 409, e.Error())
	case errors.Is(e, errMissing):
		httpx.Fail(c, 404, e.Error())
	default:
		httpx.Fail(c, 500, "Storage unavailable")
	}
}
