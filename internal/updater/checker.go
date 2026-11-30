/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/progress"
)

const (
	githubRepo       = "conductor-oss/conductor-cli"
	githubAPITimeout = 10 * time.Second
	releasesAPIURL   = "https://api.github.com/repos/" + githubRepo + "/releases/latest"
)

// UpdateInfo contains information about an available update
type UpdateInfo struct {
	LatestVersion  string
	CurrentVersion string
	DownloadURL    string
	ReleaseURL     string
}

// GitHubRelease represents the GitHub API response for a release
type GitHubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
	HTMLURL string `json:"html_url"`
}

// CheckForUpdate checks GitHub for the latest release
func CheckForUpdate(ctx context.Context, currentVersion string) (*UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, githubAPITimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPIURL, nil)
	if err != nil {
		return nil, err
	}

	// Set User-Agent header (GitHub API requirement)
	req.Header.Set("User-Agent", "conductor-cli")
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var release GitHubRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, err
	}

	// Find the appropriate asset for current platform
	assetName := getAssetName()
	downloadURL := ""
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			downloadURL = asset.BrowserDownloadURL
			break
		}
	}

	return &UpdateInfo{
		LatestVersion:  release.TagName,
		CurrentVersion: currentVersion,
		DownloadURL:    downloadURL,
		ReleaseURL:     release.HTMLURL,
	}, nil
}

// CheckAndUpdateState performs a check if needed and updates the state file
// This runs synchronously but with a timeout to avoid blocking the CLI
func CheckAndUpdateState(ctx context.Context, currentVersion string) {
	state, err := LoadState()
	if err != nil {
		// Silently fail - don't block CLI
		return
	}

	if !state.ShouldCheck() {
		return
	}

	// Use a timeout context to ensure we don't block for too long
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	updateInfo, err := CheckForUpdate(checkCtx, currentVersion)
	if err != nil {
		// Silently fail - don't block CLI or spam errors
		// Just update the timestamp so we don't retry immediately
		state.LastCheck = time.Now()
		_ = state.Save()
		return
	}

	// Update state
	state.LastCheck = time.Now()
	state.LatestVersion = updateInfo.LatestVersion
	_ = state.Save()
}

// ShouldNotifyUpdate checks if we should notify the user about an update
func ShouldNotifyUpdate(currentVersion string) (bool, string) {
	state, err := LoadState()
	if err != nil {
		return false, ""
	}

	if state.HasUpdate(currentVersion) {
		return true, state.LatestVersion
	}

	return false, ""
}

// getAssetName returns the expected asset name for the current platform
func getAssetName() string {
	// Format: conductor_<os>_<arch> or conductor_<os>_<arch>.exe for windows
	osName := runtime.GOOS
	archName := runtime.GOARCH

	// GitHub releases use Go's arch names (amd64, arm64) directly
	assetName := fmt.Sprintf("conductor_%s_%s", osName, archName)

	if runtime.GOOS == "windows" {
		assetName += ".exe"
	}

	return assetName
}

// DownloadBinary downloads the binary from the given URL
func DownloadBinary(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	pr, bar := progress.NewReader(resp.Body, resp.ContentLength, "Downloading")
	data, err := io.ReadAll(pr)
	bar.Finish()
	if err != nil {
		return nil, err
	}

	return data, nil
}
