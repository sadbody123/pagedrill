package updatecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
)

const (
	repository       = "sadbody123/pagedrill"
	SourcePageURL    = "https://github.com/" + repository
	ReleasePageURL   = SourcePageURL + "/releases"
	LatestReleaseAPI = "https://api.github.com/repos/" + repository + "/releases/latest"
)

type Checker struct {
	HTTP     *http.Client
	Endpoint string
}

func (c Checker) Check(ctx context.Context, currentVersion string) (domain.UpdateInfo, error) {
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = LatestReleaseAPI
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return domain.UpdateInfo{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "PageDrill/"+currentVersion)
	response, err := client.Do(request)
	if err != nil {
		return domain.UpdateInfo{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		// GitHub's latest endpoint excludes prereleases and drafts. An empty
		// latest version means no published stable release could be found.
		return domain.UpdateInfo{CurrentVersion: currentVersion, ReleaseURL: ReleasePageURL}, nil
	}
	if response.StatusCode != http.StatusOK {
		return domain.UpdateInfo{}, fmt.Errorf("release_check_status_%d", response.StatusCode)
	}
	var release struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if err = decoder.Decode(&release); err != nil {
		return domain.UpdateInfo{}, err
	}
	if strings.TrimSpace(release.TagName) == "" {
		return domain.UpdateInfo{}, errors.New("release_version_missing")
	}
	comparison, err := compareVersions(release.TagName, currentVersion)
	if err != nil {
		return domain.UpdateInfo{}, err
	}
	return domain.UpdateInfo{
		CurrentVersion: currentVersion,
		LatestVersion:  strings.TrimPrefix(strings.TrimSpace(release.TagName), "v"),
		Available:      comparison > 0,
		ReleaseURL:     ReleasePageURL,
		PublishedAt:    release.PublishedAt.Format(time.RFC3339Nano),
	}, nil
}

type version struct {
	major, minor, patch int
	prerelease          []string
}

func compareVersions(left, right string) (int, error) {
	a, err := parseVersion(left)
	if err != nil {
		return 0, err
	}
	b, err := parseVersion(right)
	if err != nil {
		return 0, err
	}
	for _, pair := range [][2]int{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if pair[0] > pair[1] {
			return 1, nil
		}
		if pair[0] < pair[1] {
			return -1, nil
		}
	}
	if len(a.prerelease) == 0 && len(b.prerelease) > 0 {
		return 1, nil
	}
	if len(a.prerelease) > 0 && len(b.prerelease) == 0 {
		return -1, nil
	}
	for index := 0; index < len(a.prerelease) || index < len(b.prerelease); index++ {
		if index >= len(a.prerelease) {
			return -1, nil
		}
		if index >= len(b.prerelease) {
			return 1, nil
		}
		if result := compareIdentifier(a.prerelease[index], b.prerelease[index]); result != 0 {
			return result, nil
		}
	}
	return 0, nil
}

func parseVersion(value string) (version, error) {
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	value = strings.SplitN(value, "+", 2)[0]
	parts := strings.SplitN(value, "-", 2)
	core := strings.Split(parts[0], ".")
	if len(core) != 3 {
		return version{}, fmt.Errorf("invalid_version_%q", value)
	}
	numbers := make([]int, 3)
	for index, item := range core {
		parsed, err := strconv.Atoi(item)
		if err != nil || parsed < 0 {
			return version{}, fmt.Errorf("invalid_version_%q", value)
		}
		numbers[index] = parsed
	}
	result := version{major: numbers[0], minor: numbers[1], patch: numbers[2]}
	if len(parts) == 2 {
		if parts[1] == "" {
			return version{}, fmt.Errorf("invalid_version_%q", value)
		}
		result.prerelease = strings.Split(parts[1], ".")
	}
	return result, nil
}

func compareIdentifier(left, right string) int {
	leftNumber, leftErr := strconv.Atoi(left)
	rightNumber, rightErr := strconv.Atoi(right)
	if leftErr == nil && rightErr == nil {
		if leftNumber > rightNumber {
			return 1
		}
		if leftNumber < rightNumber {
			return -1
		}
		return 0
	}
	if leftErr == nil {
		return -1
	}
	if rightErr == nil {
		return 1
	}
	return strings.Compare(left, right)
}
