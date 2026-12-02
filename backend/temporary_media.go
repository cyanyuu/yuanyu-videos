package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/disk"
	"yuanyu-studio/backend/internal/common"
)

// Settings and task receipts are private workspace files, separate from project archives.
type temporaryMediaSettings struct {
	Enabled        bool   `json:"enabled"`
	PublicURL      string `json:"publicUrl"`
	LifetimeHours  int64  `json:"lifetimeHours"`
	CleanupMinutes int64  `json:"cleanupMinutes"`
	CapacityMB     int64  `json:"capacityMB"`
	UserCapacityMB int64  `json:"userCapacityMB"`
}

type temporaryAsset struct {
	File  string `json:"file"`
	Type  string `json:"type"`
	Bytes int64  `json:"bytes"`
}

type temporaryBatch struct {
	UserID     uint             `json:"userId"`
	ExpiresAt  time.Time        `json:"expiresAt"`
	TaskID     string           `json:"taskId,omitempty"`
	GroupID    string           `json:"groupId,omitempty"`
	Submitting bool             `json:"submitting,omitempty"`
	Assets     []temporaryAsset `json:"assets"`
}

var temporaryBatchID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var temporaryToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
var temporaryFileID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (a *App) temporaryRoot() string { return filepath.Join(a.cfg.DataDir, "temporary-media") }

func readPrivateJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return common.Unmarshal(data, value)
}

func writePrivateJSON(path string, value any) error {
	data, err := common.Marshal(value)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if _, err = stage.Write(data); err != nil {
		stage.Close()
		return err
	}
	if err = stage.Sync(); err != nil {
		stage.Close()
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	return os.Rename(stage.Name(), path)
}

func (a *App) temporarySettings() (temporaryMediaSettings, error) {
	var settings temporaryMediaSettings
	err := readPrivateJSON(filepath.Join(a.cfg.DataDir, "temporary-media-settings.json"), &settings)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	return settings, err
}

func (a *App) getTemporarySettings(c *gin.Context) {
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	settings, err := a.temporarySettings()
	if err != nil {
		fail(c, 503, "Temporary media settings unavailable")
		return
	}
	response(c, 200, settings)
}

func (a *App) saveTemporarySettings(c *gin.Context) {
	var input struct {
		temporaryMediaSettings
		CurrentPassword string `json:"currentPassword"`
	}
	if !body(c, &input) {
		return
	}
	u := currentUser(c)
	if a.authLimited(c, "admin:"+strconv.FormatUint(uint64(u.ID), 10)) {
		fail(c, 429, "Too many attempts; try again later")
		return
	}
	if !passwordMatch(u.Password, input.CurrentPassword) {
		a.audit("temporary_media_settings_reauthentication_failed", u.ID, c)
		fail(c, 403, "Current administrator password is incorrect")
		return
	}
	settings := input.temporaryMediaSettings
	settings.PublicURL = strings.TrimRight(strings.TrimSpace(settings.PublicURL), "/")
	if settings.Enabled {
		public, err := url.Parse(settings.PublicURL)
		if err != nil || public.Scheme != "https" || public.Host == "" || public.User != nil || public.RawQuery != "" || public.Fragment != "" || (public.Path != "" && public.Path != "/") {
			fail(c, 400, "A public HTTPS origin is required")
			return
		}
		host := public.Hostname()
		ip := net.ParseIP(host)
		if host == "localhost" || !strings.Contains(host, ".") || (ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())) {
			fail(c, 400, "A public HTTPS origin is required")
			return
		}
		// Bound arithmetic using the existing server capacity and Go duration range.
		if settings.LifetimeHours < 1 || settings.LifetimeHours > int64((1<<63-1)/time.Hour) || settings.CleanupMinutes < 1 || settings.CleanupMinutes > settings.LifetimeHours*60 || settings.CapacityMB < 1 || settings.CapacityMB > a.cfg.TotalBytes>>20 || settings.UserCapacityMB < 1 || settings.UserCapacityMB > settings.CapacityMB {
			fail(c, 400, "Invalid temporary media limits")
			return
		}
	}
	a.temporaryMu.Lock()
	err := writePrivateJSON(filepath.Join(a.cfg.DataDir, "temporary-media-settings.json"), settings)
	a.temporaryMu.Unlock()
	if err != nil {
		fail(c, 503, "Temporary media settings unavailable")
		return
	}
	select {
	case a.temporaryWake <- struct{}{}:
	default:
	}
	a.audit("temporary_media_settings_updated", u.ID, c)
	response(c, 200, settings)
}

func (a *App) temporaryBatches() (map[string]temporaryBatch, error) {
	entries, err := os.ReadDir(a.temporaryRoot())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]temporaryBatch{}, nil
	}
	if err != nil {
		return nil, err
	}
	batches := map[string]temporaryBatch{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !temporaryBatchID.MatchString(id) {
			continue
		}
		var batch temporaryBatch
		if err = readPrivateJSON(filepath.Join(a.temporaryRoot(), entry.Name()), &batch); err != nil {
			return nil, err
		}
		batches[id] = batch
	}
	return batches, nil
}

func (a *App) deleteTemporaryBatch(id string, batch temporaryBatch) error {
	for _, asset := range batch.Assets {
		// File names originate exclusively from digest(randomToken()).
		if !temporaryFileID.MatchString(asset.File) {
			return errors.New("invalid temporary file")
		}
		if err := os.Remove(filepath.Join(a.temporaryRoot(), asset.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	err := os.Remove(filepath.Join(a.temporaryRoot(), id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *App) uploadTemporaryMedia(c *gin.Context) {
	if c.GetHeader("X-Studio-User") != strconv.FormatUint(uint64(currentUser(c).ID), 10) {
		fail(c, 409, "Account changed; reload this page")
		return
	}
	id := c.Param("batch")
	if !temporaryBatchID.MatchString(id) {
		fail(c, 400, "Invalid reference batch")
		return
	}
	select {
	case a.uploadSlots <- struct{}{}:
		defer func() { <-a.uploadSlots }()
	default:
		fail(c, 429, "Upload capacity reached; try again later")
		return
	}
	// Serialize quota reservations with publishing; no unaccounted concurrent uploads.
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	settings, err := a.temporarySettings()
	if err != nil || !settings.Enabled {
		fail(c, 503, "Temporary media hosting is not configured; use your own object storage")
		return
	}
	u := currentUser(c)
	batches, err := a.temporaryBatches()
	if err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	batch, exists := batches[id]
	if exists && (batch.UserID != u.ID || batch.Submitting || batch.TaskID != "" || !time.Now().Before(batch.ExpiresAt)) {
		fail(c, 409, "Reference batch unavailable")
		return
	}
	if !exists {
		batch = temporaryBatch{UserID: u.ID, ExpiresAt: time.Now().Add(time.Duration(settings.LifetimeHours) * time.Hour)}
	}
	var total, used int64
	for _, item := range batches {
		for _, asset := range item.Assets {
			total += asset.Bytes
			if item.UserID == u.ID {
				used += asset.Bytes
			}
		}
	}
	remaining := min((settings.CapacityMB<<20)-total, (settings.UserCapacityMB<<20)-used)
	usage, err := disk.Usage(a.cfg.DataDir)
	if err != nil || usage.Free <= uint64(a.cfg.MinFree) {
		fail(c, 507, "Temporary media capacity reached")
		return
	}
	remaining = min(remaining, int64(usage.Free)-a.cfg.MinFree)
	if remaining <= 0 {
		fail(c, 507, "Temporary media capacity reached")
		return
	}
	if err = os.MkdirAll(a.temporaryRoot(), 0700); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	stage, err := os.CreateTemp(a.temporaryRoot(), ".upload-*")
	if err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	// Sniff actual media bytes; HTML, SVG, scripts and arbitrary files cannot be hosted.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, min(a.cfg.VideoBytes, remaining))
	head := make([]byte, 512)
	n, err := io.ReadFull(c.Request.Body, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		fail(c, 413, "Reference upload failed or is too large")
		return
	}
	kind := http.DetectContentType(head[:n])
	if !strings.HasPrefix(kind, "image/") && !strings.HasPrefix(kind, "video/") && !strings.HasPrefix(kind, "audio/") {
		fail(c, 415, "Unsupported reference media type")
		return
	}
	limit := min(a.cfg.VideoBytes, remaining)
	if strings.HasPrefix(kind, "image/") {
		limit = min(a.cfg.ImageBytes, remaining)
	}
	if _, err = stage.Write(head[:n]); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	written, err := io.Copy(stage, io.LimitReader(c.Request.Body, max(0, limit-int64(n))+1))
	size := int64(n) + written
	if err != nil || size == 0 || size > limit {
		fail(c, 413, "Reference upload failed or is too large")
		return
	}
	usage, err = disk.Usage(a.cfg.DataDir)
	if err != nil || usage.Free < uint64(a.cfg.MinFree) {
		fail(c, 507, "Temporary media capacity reached")
		return
	}
	if err = stage.Close(); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	token := randomToken()
	file := digest(token)
	if err = os.Rename(stage.Name(), filepath.Join(a.temporaryRoot(), file)); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	batch.Assets = append(batch.Assets, temporaryAsset{File: file, Type: kind, Bytes: size})
	if err = writePrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), batch); err != nil {
		_ = os.Remove(filepath.Join(a.temporaryRoot(), file))
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	response(c, 201, gin.H{"url": settings.PublicURL + "/api/temporary-media/" + id + "/" + token, "expiresAt": batch.ExpiresAt})
}

func (a *App) serveTemporaryMedia(c *gin.Context) {
	id, token := c.Param("batch"), c.Param("token")
	if !temporaryBatchID.MatchString(id) || !temporaryToken.MatchString(token) {
		c.Status(404)
		return
	}
	a.temporaryMu.Lock()
	var batch temporaryBatch
	err := readPrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), &batch)
	if err != nil || !time.Now().Before(batch.ExpiresAt) {
		a.temporaryMu.Unlock()
		c.Status(404)
		return
	}
	for _, asset := range batch.Assets {
		if asset.File != digest(token) {
			continue
		}
		file, openErr := os.Open(filepath.Join(a.temporaryRoot(), asset.File))
		a.temporaryMu.Unlock()
		if openErr != nil {
			c.Status(404)
			return
		}
		defer file.Close()
		c.Header("Content-Type", asset.Type)
		// Upstream model services fetch this URL as media input. An attachment
		// disposition can make URL validators reject an otherwise valid image.
		c.Header("Content-Disposition", "inline")
		c.Header("Cache-Control", "public, max-age=3600")
		c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeContent(c.Writer, c.Request, "reference", time.Time{}, file)
		return
	}
	a.temporaryMu.Unlock()
	c.Status(404)
}

func (a *App) temporaryTaskKey(userID uint, groupID string) (string, error) {
	var owner User
	if err := a.db.First(&owner, userID).Error; err != nil || owner.Disabled {
		return "", errors.New("account unavailable")
	}
	var saved EncryptedAPIKeys
	if err := a.db.First(&saved, "user_id = ?", userID).Error; err != nil {
		return "", err
	}
	data, err := a.decryptAPIKeys(userID, saved.Ciphertext)
	if err != nil {
		return "", err
	}
	var channels []struct {
		Groups []struct {
			ID     string `json:"id"`
			APIKey string `json:"apiKey"`
		} `json:"groups"`
	}
	if err = common.Unmarshal(data, &channels); err != nil {
		return "", err
	}
	for _, channel := range channels {
		for _, group := range channel.Groups {
			if group.ID == groupID && group.APIKey != "" {
				return group.APIKey, nil
			}
		}
	}
	return "", errors.New("model group unavailable")
}

func (a *App) prepareTemporarySubmission(c *gin.Context, key string) bool {
	id := c.GetHeader("X-Studio-References")
	if id == "" {
		return true
	}
	if c.Request.Method != http.MethodPost || c.Param("path") != "/v1/videos" || !temporaryBatchID.MatchString(id) {
		fail(c, 400, "Invalid reference batch")
		return false
	}
	groupID := c.GetHeader("X-Studio-Group")
	stored, err := a.temporaryTaskKey(currentUser(c).ID, groupID)
	if err != nil || subtle.ConstantTimeCompare([]byte(key), []byte(stored)) != 1 {
		fail(c, 409, "Reference model group unavailable")
		return false
	}
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	var batch temporaryBatch
	err = readPrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), &batch)
	if err != nil || batch.UserID != currentUser(c).ID || batch.Submitting || batch.TaskID != "" || !time.Now().Before(batch.ExpiresAt) {
		fail(c, 409, "Reference batch unavailable")
		return false
	}
	batch.Submitting, batch.GroupID = true, groupID
	if err = writePrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), batch); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return false
	}
	return true
}

// Persist the receipt before returning it to the browser; cleanup survives page closure.
func (a *App) recordTemporaryTask(c *gin.Context, payload []byte) {
	id := c.GetHeader("X-Studio-References")
	if id == "" {
		return
	}
	var result struct {
		ID   string `json:"id"`
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if common.Unmarshal(payload, &result) != nil {
		return
	}
	if result.ID == "" {
		result.ID = result.Data.ID
	}
	if !videoPath.MatchString("/v1/videos/"+result.ID) || result.ID == "" || strings.Contains(result.ID, "/") {
		return
	}
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	var batch temporaryBatch
	path := filepath.Join(a.temporaryRoot(), id+".json")
	if readPrivateJSON(path, &batch) != nil || batch.UserID != currentUser(c).ID {
		return
	}
	batch.TaskID = result.ID
	if writePrivateJSON(path, batch) != nil {
		slog.Error("temporary video receipt could not be saved", "user_id", batch.UserID)
	}
}

func videoTerminal(data []byte) bool {
	var state struct {
		Status string `json:"status"`
		Data   struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if common.Unmarshal(data, &state) != nil {
		return false
	}
	if state.Status == "" {
		state.Status = state.Data.Status
	}
	switch state.Status {
	case "completed", "succeeded", "failed", "cancelled", "canceled", "expired":
		return true
	}
	return false
}

func (a *App) finishTemporaryTask(userID uint, taskID string, payload []byte) {
	if !videoTerminal(payload) {
		return
	}
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	batches, err := a.temporaryBatches()
	if err != nil {
		return
	}
	for id, batch := range batches {
		if batch.UserID == userID && batch.TaskID == taskID {
			if a.deleteTemporaryBatch(id, batch) != nil {
				slog.Warn("temporary video media cleanup deferred", "user_id", userID)
			}
		}
	}
}

func (a *App) maintainTemporaryMedia(ctx context.Context) {
	for {
		a.temporaryMu.Lock()
		settings, settingsErr := a.temporarySettings()
		batches, err := a.temporaryBatches()
		for id, batch := range batches {
			if !time.Now().Before(batch.ExpiresAt) {
				if a.deleteTemporaryBatch(id, batch) != nil {
					slog.Warn("expired temporary media cleanup deferred", "user_id", batch.UserID)
				} else {
					delete(batches, id)
				}
			}
		}
		// Recover uploads interrupted before their receipt was committed. The upload lock
		// ensures these cannot be files belonging to an in-progress request.
		if err == nil {
			keep := map[string]bool{}
			for _, batch := range batches {
				for _, asset := range batch.Assets {
					keep[asset.File] = true
				}
			}
			entries, readErr := os.ReadDir(a.temporaryRoot())
			if readErr == nil {
				for _, entry := range entries {
					name := entry.Name()
					if !entry.IsDir() && !keep[name] && (temporaryFileID.MatchString(name) || strings.HasPrefix(name, ".upload-") || strings.HasPrefix(name, ".pending-")) {
						if os.Remove(filepath.Join(a.temporaryRoot(), name)) != nil {
							slog.Warn("temporary media orphan cleanup deferred")
						}
					}
				}
			}
		}
		a.temporaryMu.Unlock()
		if err != nil || settingsErr != nil {
			slog.Warn("temporary media maintenance unavailable")
		}
		for _, batch := range batches {
			if batch.TaskID == "" || !time.Now().Before(batch.ExpiresAt) {
				continue
			}
			key, keyErr := a.temporaryTaskKey(batch.UserID, batch.GroupID)
			if keyErr != nil {
				continue
			}
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "https://yuanyuapi.cyanyuu.com/v1/videos/"+url.PathEscape(batch.TaskID), nil)
			if reqErr != nil {
				continue
			}
			req.Header.Set("Authorization", "Bearer "+key)
			res, requestErr := a.relay.Do(req)
			if requestErr != nil {
				continue
			}
			if res.StatusCode == http.StatusOK {
				data, readErr := io.ReadAll(res.Body)
				if readErr == nil {
					a.finishTemporaryTask(batch.UserID, batch.TaskID, data)
				}
			}
			res.Body.Close()
		}
		interval := time.Hour // Existing maintenance cadence while the feature is unconfigured.
		if settingsErr == nil && settings.CleanupMinutes > 0 && settings.CleanupMinutes <= int64((1<<63-1)/time.Minute) {
			interval = time.Duration(settings.CleanupMinutes) * time.Minute
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-a.temporaryWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (a *App) temporaryNotice(c *gin.Context) {
	if c.GetHeader("X-Studio-User") != strconv.FormatUint(uint64(currentUser(c).ID), 10) {
		fail(c, 409, "Account changed; reload this page")
		return
	}
	path := filepath.Join(a.cfg.DataDir, "preferences", fmt.Sprintf("temporary-notice-%d.json", currentUser(c).ID))
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	var preference struct {
		Show bool `json:"show"`
	}
	preference.Show = true
	if c.Request.Method == http.MethodPut {
		if !body(c, &preference) {
			return
		}
		if writePrivateJSON(path, preference) != nil {
			fail(c, 503, "Preference could not be saved")
			return
		}
	} else if err := readPrivateJSON(path, &preference); err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(c, 503, "Preference unavailable")
		return
	}
	response(c, 200, preference)
}
