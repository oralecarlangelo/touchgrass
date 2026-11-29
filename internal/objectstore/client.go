// Package objectstore manages explicitly allowed buckets through the S3 API.
package objectstore

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config is an operator-owned, mode-0600 connection file. Endpoint must be browser reachable.
type Config struct {
	Endpoint  string   `json:"endpoint"`
	Region    string   `json:"region"`
	AccessKey string   `json:"access_key"`
	SecretKey string   `json:"secret_key"`
	Buckets   []string `json:"buckets"`
	Writable  bool     `json:"writable"`
}

// Client holds server-side credentials and an explicit bucket allowlist.
type Client struct {
	api        *minio.Client
	httpClient *http.Client
	buckets    []string
	writable   bool
}

// Open loads optional connection configuration without exposing credentials to the browser.
func Open(path string) (*Client, error) {
	if path == "" {
		return nil, nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("reading storage connection: %w", err)
	}

	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errors.New("storage connection must be a regular mode-0600 file")
	}
	//nolint:gosec // Path comes only from operator startup configuration; regular file and mode checked above.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("loading storage connection: %w", err)
	}
	defer clear(data)

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, errors.New("invalid storage connection JSON")
	}

	return newClient(cfg)
}

// Save writes connection configuration atomically with credentials readable
// only by the Touch Grass process owner. The caller remains responsible for
// validating connectivity before replacing a working connection.
func Save(path string, cfg Config) error {
	if path == "" {
		return errors.New("storage connection path is required")
	}

	data, err := json.Marshal(cfg) //nolint:gosec // This is the private mode-0600 credential file itself.
	if err != nil {
		return fmt.Errorf("encoding storage connection: %w", err)
	}
	defer clear(data)

	directory := filepath.Dir(path)

	temporary, err := os.CreateTemp(directory, ".touchgrass-storage-*")
	if err != nil {
		return fmt.Errorf("creating storage connection: %w", err)
	}

	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("securing storage connection: %w", err)
	}

	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("writing storage connection: %w", err)
	}

	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("syncing storage connection: %w", err)
	}

	if err := temporary.Close(); err != nil {
		return fmt.Errorf("closing storage connection: %w", err)
	}

	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("replacing storage connection: %w", err)
	}

	return nil
}

func newClient(cfg Config) (*Client, error) {
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return nil, errors.New("invalid storage endpoint")
	}

	if err := validateEndpoint(endpoint); err != nil {
		return nil, err
	}

	missingCredentials := cfg.AccessKey == "" || cfg.SecretKey == ""
	if missingCredentials || len(cfg.Buckets) == 0 {
		return nil, errors.New("storage credentials and bucket allowlist are required")
	}

	api, err := minio.New(endpoint.Host, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: endpoint.Scheme == "https", Region: cfg.Region})
	if err != nil {
		return nil, fmt.Errorf("creating object storage client: %w", err)
	}

	return &Client{api: api, buckets: cfg.Buckets, writable: cfg.Writable, httpClient: newListingHTTPClient()}, nil
}

// newListingHTTPClient keeps a small pool of idle connections to the storage
// endpoint so repeated folder listings reuse one TCP/TLS connection. The
// overall timeout stays bounded and redirects are never followed.
func newListingHTTPClient() *http.Client {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{Timeout: 5 * time.Second, CheckRedirect: refuseRedirect}
	}

	pooled := transport.Clone()
	pooled.MaxIdleConnsPerHost = 8
	pooled.IdleConnTimeout = 90 * time.Second

	return &http.Client{Timeout: 5 * time.Second, Transport: pooled, CheckRedirect: refuseRedirect}
}

func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// ValidateConfig checks the connection shape without making a network call.
func ValidateConfig(cfg Config, requireBuckets bool) error {
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return errors.New("invalid storage endpoint")
	}

	if err := validateEndpoint(endpoint); err != nil {
		return err
	}

	if cfg.AccessKey == "" || cfg.SecretKey == "" || (requireBuckets && len(cfg.Buckets) == 0) {
		return errors.New("storage credentials and bucket allowlist are required")
	}

	return nil
}

// Buckets lists configured buckets, without requiring account-wide list permission.
func (c *Client) Buckets() []string { return append([]string{}, c.buckets...) }

// Writable reports the explicit operator opt-in for object writes.
func (c *Client) Writable() bool { return c.writable }

// Allowed checks every operation against the configured bucket allowlist.
func (c *Client) Allowed(bucket string) bool { return slices.Contains(c.buckets, bucket) }

// DiscoverBuckets verifies the supplied credentials and returns the buckets
// visible to them. It is intended for the admin setup flow; credentials are
// never retained by this function or returned with the result.
func DiscoverBuckets(ctx context.Context, cfg Config) ([]string, error) {
	cfg.Buckets = []string{"discovery-placeholder"}

	client, err := newClient(cfg)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	buckets, err := client.api.ListBuckets(ctx)
	if err != nil {
		return nil, errors.New("bucket discovery unavailable")
	}

	names := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		names = append(names, bucket.Name)
	}

	slices.Sort(names)

	return names, nil
}

// CheckBuckets verifies a manually supplied allowlist without requiring the
// account-wide ListAllMyBuckets permission.
func CheckBuckets(ctx context.Context, cfg Config) error {
	client, err := newClient(cfg)
	if err != nil {
		return err
	}

	for _, bucket := range cfg.Buckets {
		if _, err := client.List(ctx, bucket, ListOptions{}); err != nil {
			return errors.New("bucket access unavailable")
		}
	}

	return nil
}

func validateEndpoint(endpoint *url.URL) error {
	validScheme := endpoint.Scheme == "https" || endpoint.Scheme == "http"
	invalidOrigin := endpoint.Host == "" || endpoint.User != nil
	hasSuffix := endpoint.RawQuery != "" || endpoint.Fragment != ""

	hasPath := endpoint.Path != "" && endpoint.Path != "/"
	if !validScheme || invalidOrigin || hasSuffix || hasPath {
		return errors.New("storage endpoint must be an http or https origin")
	}

	return nil
}

// Object is bounded metadata, never object content or credentials.
type Object struct {
	Key      string    `json:"key"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Folder   bool      `json:"folder"`
}

// DefaultPageSize is the listing size used when the caller does not choose one.
const DefaultPageSize = 100

// PageSizes are the only listing sizes a caller may request.
var PageSizes = []int{50, 100, 250, 500, 1000}

// ErrInvalidPageSize reports a listing size outside PageSizes.
var ErrInvalidPageSize = errors.New("page size must be 50, 100, 250, 500 or 1000")

// ParsePageSize validates an optional page size query value; empty means the default.
func ParsePageSize(raw string) (int, error) {
	if raw == "" {
		return DefaultPageSize, nil
	}

	for _, size := range PageSizes {
		if raw == strconv.Itoa(size) {
			return size, nil
		}
	}

	return 0, ErrInvalidPageSize
}

// ListOptions selects one listing page. A zero Limit means DefaultPageSize.
type ListOptions struct {
	Prefix string
	After  string
	Limit  int
}

// Page contains one bounded listing. Prefix search is performed server-side.
type Page struct {
	Objects []Object `json:"objects"`
	Next    string   `json:"next"`
}

// List returns a single S3 page with its opaque continuation token.
func (c *Client) List(ctx context.Context, bucket string, options ListOptions) (Page, error) {
	page := Page{Objects: []Object{}}
	if !c.Allowed(bucket) {
		return page, errors.New("bucket not allowed")
	}

	limit := options.Limit
	if limit == 0 {
		limit = DefaultPageSize
	}

	if !slices.Contains(PageSizes, limit) {
		return page, ErrInvalidPageSize
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	query := url.Values{
		"list-type": {"2"},
		"max-keys":  {strconv.Itoa(limit)},
		"delimiter": {"/"},
		"prefix":    {options.Prefix},
	}
	if options.After != "" {
		query.Set("continuation-token", options.After)
	}

	signed, err := c.api.Presign(ctx, http.MethodGet, bucket, "", time.Minute, query)
	if err != nil {
		return page, fmt.Errorf("signing bucket listing: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, signed.String(), nil)
	if err != nil {
		return page, errors.New("invalid bucket listing request")
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return page, errors.New("bucket listing unavailable")
	}

	defer func() {
		// Drain a bounded remainder so the connection returns to the pool.
		if _, drainErr := io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024)); drainErr != nil {
			cancel()
		}

		if closeErr := response.Body.Close(); closeErr != nil {
			cancel()
		}
	}()

	if response.StatusCode != http.StatusOK {
		return page, fmt.Errorf("bucket listing returned status %d", response.StatusCode)
	}

	var result minio.ListBucketV2Result
	if err := xml.NewDecoder(io.LimitReader(response.Body, maxListingBytes(limit))).Decode(&result); err != nil {
		return page, errors.New("invalid bucket listing response")
	}

	return objectPage(result, limit)
}

// maxListingBytes bounds the XML body: 1 MiB per 100 entries, as before.
func maxListingBytes(limit int) int64 { return int64(limit) * 1024 * 1024 / DefaultPageSize }

func objectPage(result minio.ListBucketV2Result, limit int) (Page, error) {
	page := Page{Objects: []Object{}}
	if len(result.Contents)+len(result.CommonPrefixes) > limit {
		return page, errors.New("storage returned an oversized page")
	}

	for _, item := range result.Contents {
		page.Objects = append(page.Objects, Object{Key: item.Key, Size: item.Size, Modified: item.LastModified, Folder: strings.HasSuffix(item.Key, "/")})
	}

	for _, item := range result.CommonPrefixes {
		page.Objects = append(page.Objects, Object{Key: item.Prefix, Folder: true})
	}

	slices.SortFunc(page.Objects, func(a, b Object) int { return strings.Compare(a.Key, b.Key) })

	if result.IsTruncated {
		if result.NextContinuationToken == "" {
			return page, errors.New("storage omitted continuation token")
		}

		page.Next = result.NextContinuationToken
	}

	return page, nil
}
