package storage

import (
	"encoding/json"
	"strings"

	"aphel/fault"
)

type Settings struct {
	Driver         string
	Path           string
	Bucket         string
	Region         string
	Endpoint       *string
	AccessKeyID    *string
	AllowHTTP      bool
	ForcePathStyle bool
}

type directorySettings struct {
	Driver string `json:"driver"`
	Path   string `json:"path"`
}

type bucketSettings struct {
	Driver         string  `json:"driver"`
	Bucket         string  `json:"bucket"`
	Region         string  `json:"region"`
	Endpoint       *string `json:"endpoint"`
	AccessKeyID    *string `json:"access_key_id"`
	AllowHTTP      bool    `json:"allow_http"`
	ForcePathStyle bool    `json:"force_path_style"`
}

func Defaults() Settings { return Settings{Driver: Local, Path: "./storage"} }

func (s Settings) MarshalJSON() ([]byte, error) {
	if s.Driver == S3 {
		return json.Marshal(bucketSettings{s.Driver, s.Bucket, s.Region, s.Endpoint, s.AccessKeyID, s.AllowHTTP, s.ForcePathStyle})
	}
	return json.Marshal(directorySettings{s.Driver, s.Path})
}

func (s *Settings) UnmarshalJSON(content []byte) error {
	var kind directorySettings
	if err := json.Unmarshal(content, &kind); err != nil {
		return err
	}
	if kind.Driver != S3 {
		*s = Settings{Driver: Local, Path: kind.Path}
		return nil
	}
	read := bucketSettings{Bucket: "aphel", Region: "us-east-1", ForcePathStyle: true}
	if err := json.Unmarshal(content, &read); err != nil {
		return err
	}
	*s = Settings{
		Driver: S3, Bucket: read.Bucket, Region: read.Region, Endpoint: read.Endpoint,
		AccessKeyID: read.AccessKeyID, AllowHTTP: read.AllowHTTP, ForcePathStyle: read.ForcePathStyle,
	}
	return nil
}

func (s Settings) Check(problems *fault.Problems) {
	if s.Driver != S3 {
		problems.Check("storage.path", required(s.Path))
		return
	}
	problems.Check("storage.bucket", required(s.Bucket))
	problems.Check("storage.region", required(s.Region))
	if s.Endpoint != nil && !reachable(*s.Endpoint, s.AllowHTTP) {
		problems.Check("storage.endpoint", "must be an https URL (http only when allowed)")
	}
}

func required(value string) string {
	if strings.TrimSpace(value) == "" {
		return "is required"
	}
	return ""
}

func reachable(address string, insecure bool) bool {
	rest, ok := strings.CutPrefix(address, "https://")
	if !ok && insecure {
		rest, ok = strings.CutPrefix(address, "http://")
	}
	return ok && rest != "" && len(strings.Fields(rest)) == 1 && strings.TrimSpace(rest) == rest
}
