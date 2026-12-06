package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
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
	"github.com/minio/minio-go/v7"
	minioCredentials "github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/shirou/gopsutil/v4/disk"
	"yuanyu-studio/backend/internal/common"
)

// Settings and task receipts are private workspace files, separate from project archives.
type temporaryMediaSettings struct {
	Enabled        bool   `json:"enabled"`
	StorageMode    string `json:"storageMode"`
	PublicURL      string `json:"publicUrl"`
	RemoteAPIURL   string `json:"remoteApiUrl"`
	Endpoint       string `json:"endpoint"`
	Region         string `json:"region"`
	Bucket         string `json:"bucket"`
	PublicBaseURL  string `json:"publicBaseUrl"`
	ForcePathStyle bool   `json:"forcePathStyle"`
	ObjectPrefix   string `json:"objectPrefix"`
	LifetimeHours  int64  `json:"lifetimeHours"`
	CleanupMinutes int64  `json:"cleanupMinutes"`
	CapacityMB     int64  `json:"capacityMB"`
	UserCapacityMB int64  `json:"userCapacityMB"`
}

type temporaryAsset struct {
	File            string `json:"file"`
	ObjectKey       string `json:"objectKey,omitempty"`
	ObjectBucket    string `json:"objectBucket,omitempty"`
	ObjectURL       string `json:"objectUrl,omitempty"`
	ObjectEndpoint  string `json:"objectEndpoint,omitempty"`
	ObjectRegion    string `json:"objectRegion,omitempty"`
	ObjectPathStyle bool   `json:"objectPathStyle,omitempty"`
	RemoteURL       string `json:"remoteUrl,omitempty"`
	Type            string `json:"type"`
	Bytes           int64  `json:"bytes"`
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
		settings.StorageMode = "local"
		return settings, nil
	}
	if settings.StorageMode == "" {
		settings.StorageMode = "local"
	}
	return settings, err
}

func (a *App) temporaryStorageCipher() (cipher.AEAD, error) {
	if len(a.cfg.APIKeyEncryptionKey) != 32 {
		return nil, errors.New("server key encryption is not configured")
	}
	block, err := aes.NewCipher(a.cfg.APIKeyEncryptionKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (a *App) temporaryStorageSecrets() (string, string, error) {
	var encrypted string
	err := readPrivateJSON(filepath.Join(a.cfg.DataDir, "temporary-media-secrets.json"), &encrypted)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	sealed, err := base64.RawStdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", "", err
	}
	gcm, err := a.temporaryStorageCipher()
	if err != nil || len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return "", "", errors.New("invalid temporary media credentials")
	}
	data, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("yuanyu-studio:temporary-media:v1"))
	if err != nil {
		return "", "", err
	}
	var secrets struct {
		AccessKeyID     string `json:"accessKeyId"`
		SecretAccessKey string `json:"secretAccessKey"`
	}
	err = common.Unmarshal(data, &secrets)
	return secrets.AccessKeyID, secrets.SecretAccessKey, err
}

func (a *App) temporaryStorageClient(settings temporaryMediaSettings) (*minio.Client, error) {
	accessKeyID, secretAccessKey, err := a.temporaryStorageSecrets()
	if err != nil || accessKeyID == "" || secretAccessKey == "" {
		return nil, errors.New("temporary object storage credentials are unavailable")
	}
	endpoint, err := url.Parse(settings.Endpoint)
	if err != nil {
		return nil, err
	}
	return minio.New(endpoint.Host, &minio.Options{
		Creds:  minioCredentials.NewStaticV4(accessKeyID, secretAccessKey, ""),
		Secure: endpoint.Scheme == "https",
		Region: settings.Region,
		BucketLookup: func() minio.BucketLookupType {
			if settings.ForcePathStyle {
				return minio.BucketLookupPath
			}
			return minio.BucketLookupAuto
		}(),
	})
}

func temporaryStorageView(settings temporaryMediaSettings, configured bool) gin.H {
	return gin.H{
		"enabled": settings.Enabled, "storageMode": settings.StorageMode, "publicUrl": settings.PublicURL,
		"endpoint": settings.Endpoint, "region": settings.Region, "bucket": settings.Bucket,
		"publicBaseUrl": settings.PublicBaseURL, "forcePathStyle": settings.ForcePathStyle,
		"objectPrefix": settings.ObjectPrefix, "credentialsConfigured": configured, "accessKeyId": "", "secretAccessKey": "",
		"remoteApiUrl":  settings.RemoteAPIURL,
		"lifetimeHours": settings.LifetimeHours, "cleanupMinutes": settings.CleanupMinutes,
		"capacityMB": settings.CapacityMB, "userCapacityMB": settings.UserCapacityMB,
	}
}

func (a *App) getTemporarySettings(c *gin.Context) {
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	settings, err := a.temporarySettings()
	if err != nil {
		fail(c, 503, "Temporary media settings unavailable")
		return
	}
	accessKeyID, secretAccessKey, err := a.temporaryStorageSecrets()
	if err != nil {
		fail(c, 503, "Temporary media settings unavailable")
		return
	}
	response(c, 200, temporaryStorageView(settings, accessKeyID != "" && secretAccessKey != ""))
}

func (a *App) saveTemporarySettings(c *gin.Context) {
	var input struct {
		temporaryMediaSettings
		CurrentPassword string `json:"currentPassword"`
		AccessKeyID     string `json:"accessKeyId"`
		SecretAccessKey string `json:"secretAccessKey"`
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
	settings.RemoteAPIURL = strings.TrimRight(strings.TrimSpace(settings.RemoteAPIURL), "/")
	settings.StorageMode = strings.TrimSpace(settings.StorageMode)
	if settings.StorageMode == "" {
		settings.StorageMode = "local"
	}
	settings.Endpoint = strings.TrimRight(strings.TrimSpace(settings.Endpoint), "/")
	settings.Region = strings.TrimSpace(settings.Region)
	settings.Bucket = strings.TrimSpace(settings.Bucket)
	settings.PublicBaseURL = strings.TrimRight(strings.TrimSpace(settings.PublicBaseURL), "/")
	settings.ObjectPrefix = strings.Trim(strings.TrimSpace(settings.ObjectPrefix), "/")
	if settings.Enabled {
		if settings.StorageMode != "local" && settings.StorageMode != "s3" && settings.StorageMode != "remote" {
			fail(c, 400, "Invalid temporary storage mode")
			return
		}
		if settings.StorageMode == "local" {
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
		} else if settings.StorageMode == "remote" {
			remote, remoteErr := url.Parse(settings.RemoteAPIURL)
			if remoteErr != nil || remote == nil || remote.Scheme != "https" || remote.Host == "" || remote.User != nil || remote.RawQuery != "" || remote.Fragment != "" || a.cfg.TemporaryMediaServiceKey == "" {
				fail(c, 400, "Invalid remote temporary media settings")
				return
			}
		} else {
			endpoint, endpointErr := url.Parse(settings.Endpoint)
			public, publicErr := url.Parse(settings.PublicBaseURL)
			if endpointErr != nil || endpoint == nil || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") || publicErr != nil || public == nil || public.Scheme != "https" || public.Host == "" || public.User != nil || public.RawQuery != "" || public.Fragment != "" || settings.Region == "" || settings.Bucket == "" || strings.ContainsAny(settings.Bucket, "/\\?#") || strings.ContainsAny(settings.ObjectPrefix, "\\?#") {
				fail(c, 400, "Invalid temporary object storage settings")
				return
			}
		}
		// Bound arithmetic using the existing server capacity and Go duration range.
		if settings.LifetimeHours < 1 || settings.LifetimeHours > int64((1<<63-1)/time.Hour) || settings.CleanupMinutes < 1 || settings.CleanupMinutes > settings.LifetimeHours*60 || settings.CapacityMB < 1 || settings.CapacityMB > a.cfg.TotalBytes>>20 || settings.UserCapacityMB < 1 || settings.UserCapacityMB > settings.CapacityMB {
			fail(c, 400, "Invalid temporary media limits")
			return
		}
	}
	a.temporaryMu.Lock()
	accessKeyID, secretAccessKey, err := a.temporaryStorageSecrets()
	if err == nil && input.AccessKeyID != "" && input.SecretAccessKey != "" {
		accessKeyID, secretAccessKey = strings.TrimSpace(input.AccessKeyID), input.SecretAccessKey
	}
	if err == nil && settings.Enabled && settings.StorageMode == "s3" && (accessKeyID == "" || secretAccessKey == "") {
		err = errors.New("temporary object storage credentials are required")
	}
	if err == nil && (input.AccessKeyID != "" || input.SecretAccessKey != "") {
		if input.AccessKeyID == "" || input.SecretAccessKey == "" {
			err = errors.New("both temporary object storage credentials are required")
		} else {
			var data []byte
			data, err = common.Marshal(gin.H{"accessKeyId": accessKeyID, "secretAccessKey": secretAccessKey})
			if err == nil {
				var gcm cipher.AEAD
				gcm, err = a.temporaryStorageCipher()
				if err == nil {
					nonce := make([]byte, gcm.NonceSize())
					_, err = rand.Read(nonce)
					if err == nil {
						sealed := gcm.Seal(nonce, nonce, data, []byte("yuanyu-studio:temporary-media:v1"))
						err = writePrivateJSON(filepath.Join(a.cfg.DataDir, "temporary-media-secrets.json"), base64.RawStdEncoding.EncodeToString(sealed))
					}
				}
			}
		}
	}
	if err == nil {
		err = writePrivateJSON(filepath.Join(a.cfg.DataDir, "temporary-media-settings.json"), settings)
	}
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
	response(c, 200, temporaryStorageView(settings, accessKeyID != "" && secretAccessKey != ""))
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
	settings, settingsErr := a.temporarySettings()
	var client *minio.Client
	for _, asset := range batch.Assets {
		if asset.RemoteURL != "" {
			parts := strings.Split(strings.Trim(asset.RemoteURL, "/"), "/")
			if len(parts) == 0 {
				return errors.New("invalid remote temporary URL")
			}
			token := parts[len(parts)-1]
			public, err := url.Parse(asset.RemoteURL)
			if err != nil {
				return err
			}
			public.Path = "/api/temporary-media/service/" + id + "/" + token
			request, err := http.NewRequest(http.MethodDelete, public.String(), nil)
			if err != nil {
				return err
			}
			request.Header.Set("X-Temporary-Media-Service-Key", a.cfg.TemporaryMediaServiceKey)
			response, err := a.relay.Do(request)
			if err != nil || response.StatusCode >= 300 {
				if response != nil {
					response.Body.Close()
				}
				return errors.New("remote temporary media deletion failed")
			}
			response.Body.Close()
			continue
		}
		if asset.ObjectKey != "" {
			if settingsErr != nil {
				return settingsErr
			}
			if client == nil {
				var err error
				storage := settings
				storage.Endpoint = asset.ObjectEndpoint
				storage.Region = asset.ObjectRegion
				storage.ForcePathStyle = asset.ObjectPathStyle
				client, err = a.temporaryStorageClient(storage)
				if err != nil {
					return err
				}
			}
			if err := client.RemoveObject(context.Background(), asset.ObjectBucket, asset.ObjectKey, minio.RemoveObjectOptions{}); err != nil {
				return err
			}
			continue
		}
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
	if settings.StorageMode == "remote" {
		stage, stageErr := os.CreateTemp(a.cfg.DataDir, ".temporary-upload-*")
		if stageErr != nil {
			fail(c, 503, "Temporary media storage unavailable")
			return
		}
		stageName := stage.Name()
		defer os.Remove(stageName)
		size, copyErr := io.Copy(stage, io.LimitReader(c.Request.Body, a.cfg.VideoBytes+1))
		if copyErr != nil || size > a.cfg.VideoBytes {
			stage.Close()
			fail(c, 413, "Reference upload failed or is too large")
			return
		}
		if err = stage.Close(); err != nil {
			fail(c, 503, "Temporary media storage unavailable")
			return
		}
		body, openErr := os.Open(stageName)
		if openErr != nil {
			fail(c, 503, "Temporary media storage unavailable")
			return
		}
		defer body.Close()
		request, requestErr := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, settings.RemoteAPIURL+"/api/temporary-media/service/"+c.Param("batch"), body)
		if requestErr != nil {
			fail(c, 503, "Remote temporary media unavailable")
			return
		}
		request.ContentLength = size
		request.Header.Set("Content-Type", c.GetHeader("Content-Type"))
		request.Header.Set("X-Temporary-Media-Service-Key", a.cfg.TemporaryMediaServiceKey)
		response, requestErr := a.relay.Do(request)
		if requestErr != nil {
			remote, _ := url.Parse(settings.RemoteAPIURL)
			slog.Warn("remote temporary media request failed", "host", remote.Hostname(), "error", requestErr)
			fail(c, 503, "Remote temporary media unavailable")
			return
		}
		defer response.Body.Close()
		data, readErr := io.ReadAll(response.Body)
		if readErr != nil || response.StatusCode >= 300 {
			slog.Warn("remote temporary media upload rejected", "status", response.StatusCode)
			fail(c, 503, "Remote temporary media upload failed")
			return
		}
		var remote struct {
			URL       string    `json:"url"`
			ExpiresAt time.Time `json:"expiresAt"`
		}
		if common.Unmarshal(data, &remote) != nil || remote.URL == "" {
			fail(c, 503, "Remote temporary media upload failed")
			return
		}
		u := currentUser(c)
		batch := temporaryBatch{UserID: u.ID, ExpiresAt: remote.ExpiresAt, Assets: []temporaryAsset{{File: digest(remote.URL), RemoteURL: remote.URL}}}
		err = os.MkdirAll(a.temporaryRoot(), 0700)
		if err == nil {
			err = writePrivateJSON(filepath.Join(a.temporaryRoot(), c.Param("batch")+".json"), batch)
		}
		if err != nil {
			fail(c, 503, "Temporary media storage unavailable")
			return
		}
		responseData, _ := common.Marshal(gin.H{"url": remote.URL, "expiresAt": remote.ExpiresAt})
		c.Data(http.StatusCreated, "application/json", responseData)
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
	asset := temporaryAsset{File: file, Type: kind, Bytes: size}
	var client *minio.Client
	if settings.StorageMode == "s3" {
		var clientErr error
		client, clientErr = a.temporaryStorageClient(settings)
		if clientErr != nil {
			fail(c, 503, "Temporary object storage unavailable")
			return
		}
		asset.ObjectKey = strings.Trim(settings.ObjectPrefix+"/"+file, "/")
		asset.ObjectBucket = settings.Bucket
		asset.ObjectURL = settings.PublicBaseURL
		asset.ObjectEndpoint = settings.Endpoint
		asset.ObjectRegion = settings.Region
		asset.ObjectPathStyle = settings.ForcePathStyle
		if _, err = client.FPutObject(c.Request.Context(), settings.Bucket, asset.ObjectKey, stage.Name(), minio.PutObjectOptions{ContentType: kind}); err != nil {
			fail(c, 503, "Temporary object upload failed")
			return
		}
	} else if err = os.Rename(stage.Name(), filepath.Join(a.temporaryRoot(), file)); err != nil {
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	batch.Assets = append(batch.Assets, asset)
	if err = writePrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), batch); err != nil {
		if asset.ObjectKey != "" {
			if client != nil {
				_ = client.RemoveObject(c.Request.Context(), asset.ObjectBucket, asset.ObjectKey, minio.RemoveObjectOptions{})
			}
		} else {
			_ = os.Remove(filepath.Join(a.temporaryRoot(), file))
		}
		fail(c, 503, "Temporary media storage unavailable")
		return
	}
	publicURL := settings.PublicURL + "/api/temporary-media/" + id + "/" + token
	if asset.ObjectKey != "" {
		publicURL = strings.TrimRight(asset.ObjectURL, "/") + "/" + asset.ObjectKey
	}
	response(c, 201, gin.H{"url": publicURL, "expiresAt": batch.ExpiresAt})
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
		if asset.ObjectKey != "" {
			a.temporaryMu.Unlock()
			c.Redirect(http.StatusTemporaryRedirect, strings.TrimRight(asset.ObjectURL, "/")+"/"+asset.ObjectKey)
			return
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

func (a *App) serviceUploadTemporaryMedia(c *gin.Context) {
	if a.cfg.TemporaryMediaServiceKey == "" {
		c.Status(http.StatusNotFound)
		return
	}
	c.Set("user", User{ID: 0})
	c.Request.Header.Set("X-Studio-User", "0")
	a.uploadTemporaryMedia(c)
}

func (a *App) serviceDeleteTemporaryMedia(c *gin.Context) {
	if a.cfg.TemporaryMediaServiceKey == "" {
		c.Status(http.StatusNotFound)
		return
	}
	id, token := c.Param("batch"), c.Param("token")
	if !temporaryBatchID.MatchString(id) || !temporaryToken.MatchString(token) {
		c.Status(http.StatusNotFound)
		return
	}
	a.temporaryMu.Lock()
	defer a.temporaryMu.Unlock()
	var batch temporaryBatch
	if err := readPrivateJSON(filepath.Join(a.temporaryRoot(), id+".json"), &batch); err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	for _, asset := range batch.Assets {
		if asset.File == digest(token) {
			if err := a.deleteTemporaryBatch(id, batch); err != nil {
				c.Status(http.StatusServiceUnavailable)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
	}
	c.Status(http.StatusNotFound)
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
		ID     string `json:"id"`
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
