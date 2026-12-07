package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	verifiedDownloadLimit  = int64(512 * 1024 * 1024)
	defaultDownloadTimeout = 15 * time.Minute
	defaultStallTimeout    = 20 * time.Second
)

var ErrArtifactIntegrity = errors.New("downloaded artifact integrity check failed")

type downloadStallError struct {
	timeout time.Duration
}

func (e downloadStallError) Error() string {
	return fmt.Sprintf("artifact download stalled for %s", e.timeout)
}

func (e downloadStallError) Timeout() bool   { return true }
func (e downloadStallError) Temporary() bool { return true }

type downloadPartMetadata struct {
	ETag           string `json:"etag,omitempty"`
	LastModified   string `json:"lastModified,omitempty"`
	ExpectedSHA256 string `json:"expectedSha256"`
	TotalBytes     int64  `json:"totalBytes,omitempty"`
}

// VerifiedHTTPDownloader saves one bounded archive in a private staging
// directory and publishes it there only after its expected digest matches.
// Partial downloads are stored in <destination>.part with a sidecar
// <destination>.part.json so transient interruptions can resume via HTTP Range.
type VerifiedHTTPDownloader struct {
	Client       *http.Client
	StallTimeout time.Duration
}

func (d VerifiedHTTPDownloader) stallTimeout() time.Duration {
	if d.StallTimeout > 0 {
		return d.StallTimeout
	}
	return defaultStallTimeout
}

func (d VerifiedHTTPDownloader) httpClient() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport := base.Clone()
		transport.ResponseHeaderTimeout = d.stallTimeout()
		return &http.Client{Timeout: defaultDownloadTimeout, Transport: transport}
	}
	return &http.Client{Timeout: defaultDownloadTimeout}
}

// VerifiedArchive verifies the digest inside the acquisition attempt so a
// checksum mismatch never falls through to a mirror. When DestinationDir is
// set, partial downloads are stored there so transient interruptions and
// mirror failovers can resume via HTTP Range instead of being wiped with the
// per-attempt staging directory.
type VerifiedArchive struct {
	Downloader     VerifiedHTTPDownloader
	SHA256         string
	DestinationDir string
	Report         func(Route, int64, int64, bool)
}

func (a VerifiedArchive) Attempt(ctx context.Context, request AttemptRequest) (AttemptResult, error) {
	dir := request.StagingPath
	if strings.TrimSpace(a.DestinationDir) != "" {
		dir = a.DestinationDir
	}
	path := filepath.Join(dir, request.Identity.Filename)
	err := a.Downloader.Download(ctx, request.Candidate.Location, path, a.SHA256, func(received, total int64, known bool) {
		if a.Report != nil {
			a.Report(request.Candidate.Route, received, total, known)
		}
	})
	if errors.Is(err, ErrArtifactIntegrity) {
		return AttemptResult{}, Failure{Kind: FailureIntegrity, Summary: "artifact integrity verification failed", Cause: err}
	}
	if err != nil {
		failure := classifyMetadataHTTPFailure(err)
		failure.Summary = "artifact download failed"
		return AttemptResult{}, failure
	}
	return AttemptResult{ResolvedIdentity: request.Identity, PayloadPath: path, Integrity: IntegrityEvidence{Algorithm: "sha256", Digest: strings.ToLower(a.SHA256)}}, nil
}

func (d VerifiedHTTPDownloader) Download(ctx context.Context, source, destination, expectedSHA256 string, report func(int64, int64, bool)) error {
	return d.download(ctx, source, destination, expectedSHA256, report, true)
}

func (d VerifiedHTTPDownloader) download(ctx context.Context, source, destination, expectedSHA256 string, report func(int64, int64, bool), allowRangeRetry bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	expected := strings.TrimSpace(expectedSHA256)
	part := destination + ".part"
	metaPath := destination + ".part.json"
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}

	resumeOffset, resumeMeta, canResume := inspectResumablePart(part, metaPath, expected)

	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	request, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	if canResume {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeOffset))
		if etag := strings.TrimSpace(resumeMeta.ETag); etag != "" {
			request.Header.Set("If-Range", etag)
		} else if lastModified := strings.TrimSpace(resumeMeta.LastModified); lastModified != "" {
			request.Header.Set("If-Range", lastModified)
		}
	}

	client := d.httpClient()
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusRequestedRangeNotSatisfiable:
		if !canResume {
			return fmt.Errorf("artifact download returned status %d", response.StatusCode)
		}
		if resumeMeta.TotalBytes > 0 && resumeOffset == resumeMeta.TotalBytes {
			if err := verifyFileSHA256(part, expected); err == nil {
				if report != nil {
					report(resumeOffset, resumeMeta.TotalBytes, true)
				}
				if err := os.Rename(part, destination); err != nil {
					removePartArtifacts(part, metaPath)
					return err
				}
				_ = os.Remove(metaPath)
				return nil
			}
		}
		removePartArtifacts(part, metaPath)
		_ = response.Body.Close()
		if allowRangeRetry {
			return d.download(ctx, source, destination, expectedSHA256, report, false)
		}
		return fmt.Errorf("artifact download returned status %d", response.StatusCode)

	case http.StatusPartialContent:
		if !canResume {
			return fmt.Errorf("artifact download returned status %d", response.StatusCode)
		}
		crStart, _, crTotal, crHasTotal, ok := parseContentRange(response.Header.Get("Content-Range"))
		if !ok || crStart != resumeOffset {
			return fmt.Errorf("artifact download returned invalid content-range %q", response.Header.Get("Content-Range"))
		}
		totalBytes := int64(-1)
		hasTotal := false
		switch {
		case crHasTotal:
			totalBytes = crTotal
			hasTotal = true
		case response.ContentLength >= 0:
			totalBytes = resumeOffset + response.ContentLength
			hasTotal = true
		case resumeMeta.TotalBytes > 0:
			totalBytes = resumeMeta.TotalBytes
			hasTotal = true
		}
		if hasTotal && totalBytes > verifiedDownloadLimit {
			return errors.New("artifact exceeds the download limit")
		}
		info, err := os.Lstat(part)
		if err != nil || !info.Mode().IsRegular() || info.Size() != resumeOffset {
			return errors.New("resumable partial artifact changed before append")
		}
		meta := mergePartMetadata(resumeMeta, response, expected, totalBytes, hasTotal)
		if err := writePartMetadata(metaPath, meta); err != nil {
			return err
		}
		file, err := os.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		remainingLimit := verifiedDownloadLimit - resumeOffset
		bodyReader := &stallReader{
			ctx:     ctx,
			reader:  response.Body,
			cancel:  cancelAttempt,
			closer:  response.Body,
			timeout: d.stallTimeout(),
		}
		reader := &progressReader{
			reader:   io.LimitReader(bodyReader, remainingLimit+1),
			report:   report,
			received: resumeOffset,
			total:    totalBytes,
			hasTotal: hasTotal,
		}
		written, copyErr := io.Copy(file, reader)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			removePartArtifacts(part, metaPath)
			return closeErr
		}
		if resumeOffset+written > verifiedDownloadLimit {
			removePartArtifacts(part, metaPath)
			return errors.New("artifact exceeds the download limit")
		}
		if err := verifyFileSHA256(part, expected); err != nil {
			removePartArtifacts(part, metaPath)
			return err
		}
		if err := os.Rename(part, destination); err != nil {
			removePartArtifacts(part, metaPath)
			return err
		}
		_ = os.Remove(metaPath)
		return nil

	case http.StatusOK:
		if response.ContentLength > verifiedDownloadLimit {
			return errors.New("artifact exceeds the download limit")
		}
		removePartArtifacts(part, metaPath)
		file, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		meta := downloadPartMetadata{
			ETag:           strings.TrimSpace(response.Header.Get("ETag")),
			LastModified:   strings.TrimSpace(response.Header.Get("Last-Modified")),
			ExpectedSHA256: expected,
		}
		if response.ContentLength > 0 {
			meta.TotalBytes = response.ContentLength
		}
		if err := writePartMetadata(metaPath, meta); err != nil {
			_ = file.Close()
			removePartArtifacts(part, metaPath)
			return err
		}
		hash := sha256.New()
		bodyReader := &stallReader{
			ctx:     ctx,
			reader:  response.Body,
			cancel:  cancelAttempt,
			closer:  response.Body,
			timeout: d.stallTimeout(),
		}
		reader := &progressReader{
			reader:   io.LimitReader(bodyReader, verifiedDownloadLimit+1),
			report:   report,
			total:    response.ContentLength,
			hasTotal: response.ContentLength >= 0,
		}
		writer := io.MultiWriter(file, hash)
		received, copyErr := io.Copy(writer, reader)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			removePartArtifacts(part, metaPath)
			return closeErr
		}
		if received > verifiedDownloadLimit {
			removePartArtifacts(part, metaPath)
			return errors.New("artifact exceeds the download limit")
		}
		actual := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(expected, actual) {
			removePartArtifacts(part, metaPath)
			return fmt.Errorf("%w: expected %s", ErrArtifactIntegrity, expected)
		}
		if err := os.Rename(part, destination); err != nil {
			removePartArtifacts(part, metaPath)
			return err
		}
		_ = os.Remove(metaPath)
		return nil

	default:
		return fmt.Errorf("artifact download returned status %d", response.StatusCode)
	}
}

func inspectResumablePart(part, metaPath, expectedSHA256 string) (int64, downloadPartMetadata, bool) {
	if expectedSHA256 == "" {
		return 0, downloadPartMetadata{}, false
	}
	partInfo, err := os.Lstat(part)
	if err != nil || !partInfo.Mode().IsRegular() {
		return 0, downloadPartMetadata{}, false
	}
	if partInfo.Size() <= 0 || partInfo.Size() >= verifiedDownloadLimit {
		return 0, downloadPartMetadata{}, false
	}
	metaInfo, err := os.Lstat(metaPath)
	if err != nil || !metaInfo.Mode().IsRegular() {
		return 0, downloadPartMetadata{}, false
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return 0, downloadPartMetadata{}, false
	}
	var meta downloadPartMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return 0, downloadPartMetadata{}, false
	}
	if !strings.EqualFold(strings.TrimSpace(meta.ExpectedSHA256), expectedSHA256) {
		return 0, downloadPartMetadata{}, false
	}
	return partInfo.Size(), meta, true
}

func mergePartMetadata(previous downloadPartMetadata, response *http.Response, expectedSHA256 string, totalBytes int64, hasTotal bool) downloadPartMetadata {
	meta := downloadPartMetadata{
		ETag:           strings.TrimSpace(previous.ETag),
		LastModified:   strings.TrimSpace(previous.LastModified),
		ExpectedSHA256: expectedSHA256,
		TotalBytes:     previous.TotalBytes,
	}
	if etag := strings.TrimSpace(response.Header.Get("ETag")); etag != "" {
		meta.ETag = etag
	}
	if lastModified := strings.TrimSpace(response.Header.Get("Last-Modified")); lastModified != "" {
		meta.LastModified = lastModified
	}
	if hasTotal && totalBytes > 0 {
		meta.TotalBytes = totalBytes
	}
	return meta
}

func writePartMetadata(metaPath string, meta downloadPartMetadata) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	_ = os.Remove(metaPath)
	return os.WriteFile(metaPath, data, 0o600)
}

func removePartArtifacts(part, metaPath string) {
	_ = os.Remove(part)
	_ = os.Remove(metaPath)
}

func verifyFileSHA256(path, expectedSHA256 string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(strings.TrimSpace(expectedSHA256), actual) {
		return fmt.Errorf("%w: expected %s", ErrArtifactIntegrity, strings.TrimSpace(expectedSHA256))
	}
	return nil
}

func parseContentRange(header string) (start, end, total int64, hasTotal, ok bool) {
	trimmed := strings.TrimSpace(header)
	if !strings.HasPrefix(strings.ToLower(trimmed), "bytes ") {
		return 0, 0, 0, false, false
	}
	spec := strings.TrimSpace(trimmed[len("bytes "):])
	rangePart, totalPart, found := strings.Cut(spec, "/")
	if !found {
		return 0, 0, 0, false, false
	}
	startStr, endStr, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false, false
	}
	startVal, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || startVal < 0 {
		return 0, 0, 0, false, false
	}
	endVal, err := strconv.ParseInt(endStr, 10, 64)
	if err != nil || endVal < startVal {
		return 0, 0, 0, false, false
	}
	if totalPart == "*" {
		return startVal, endVal, -1, false, true
	}
	totalVal, err := strconv.ParseInt(totalPart, 10, 64)
	if err != nil || totalVal <= endVal {
		return 0, 0, 0, false, false
	}
	return startVal, endVal, totalVal, true, true
}

type stallReader struct {
	ctx     context.Context
	reader  io.Reader
	cancel  func()
	closer  io.Closer
	timeout time.Duration
	stalled atomic.Bool
}

func (r *stallReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	timer := time.AfterFunc(r.timeout, func() {
		r.stalled.Store(true)
		if r.cancel != nil {
			r.cancel()
		}
		if r.closer != nil {
			_ = r.closer.Close()
		}
	})
	n, err := r.reader.Read(p)
	timer.Stop()
	if err != nil {
		if ctxErr := r.ctx.Err(); ctxErr != nil {
			return n, ctxErr
		}
		if r.stalled.Load() {
			return n, downloadStallError{timeout: r.timeout}
		}
	}
	return n, err
}

type progressReader struct {
	reader   io.Reader
	report   func(int64, int64, bool)
	received int64
	total    int64
	hasTotal bool
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.received += int64(n)
	if r.report != nil {
		r.report(r.received, r.total, r.hasTotal)
	}
	return n, err
}
