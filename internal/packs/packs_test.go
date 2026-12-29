// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package packs

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The index workflow verifies the index it replaces against the identity
// localcloud trusts; a drift between the two breaks every rebuild.
func TestIndexWorkflowPassesTheTrustedIdentity(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "index.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "IDENTITY: "+IndexWorkflow+"\n") {
		t.Errorf("index.yml's IDENTITY is not packs.IndexWorkflow (%s)", IndexWorkflow)
	}
}

func TestHost(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // the dev files LoadDev reads
	lock := filepath.Join(t.TempDir(), "localcloud.lock")
	h, err := Host(Config{Stderr: io.Discard, Requires: map[string]string{"aws": ">= 0.0.0, < 0.1.0"}, LockPath: lock})
	if err != nil {
		t.Fatal(err)
	}
	if h.Namespace != Namespace || h.LockPath != lock ||
		h.Requires["localcloud-io/cloud/aws/pack"] != ">= 0.0.0, < 0.1.0" {
		t.Errorf("host %+v", h)
	}
	if len(h.Families) != 1 || h.Families[0].Name != "cloud-pack-aws" || h.Families[0].Type != "cloud/aws" {
		t.Errorf("families %+v", h.Families)
	}
	if _, err := h.FamilySet(); err != nil {
		t.Error(err)
	}
	signer := regexp.MustCompile(h.Trust[0].Identity)
	for id, want := range map[string]bool{
		"https://github.com/localcloud-io/localcloud-aws/.github/workflows/publish-plugin.yml@refs/tags/v0.0.0": true,
		"https://github.com/someone-else/localcloud-aws/.github/workflows/publish-plugin.yml@refs/tags/v0.0.0":  false,
	} {
		if signer.MatchString(id) != want {
			t.Errorf("signer %s: %t", id, !want)
		}
	}
	index := regexp.MustCompile(h.IndexTrust[0].Identity)
	for id, want := range map[string]bool{
		"https://github.com/localcloud-io/localcloud/.github/workflows/index.yml@refs/heads/main":      true,
		"https://github.com/localcloud-io/localcloud/.github/workflows/index.yml@refs/heads/feature":   false,
		"https://github.com/localcloud-io/plugin-registry/.github/workflows/index.yml@refs/heads/main": false,
	} {
		if index.MatchString(id) != want {
			t.Errorf("index %s: %t", id, !want)
		}
	}
	if _, err := Host(Config{Requires: map[string]string{"Bad_Cloud": "*"}}); err == nil {
		t.Error("a bad cloud name was taken")
	}
}
