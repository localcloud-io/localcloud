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

// The add-ons' plugins are required under localcloud's namespace, in the
// cluster add-on family, beside the packs.
func TestHostWithAddons(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	h, err := Host(Config{
		Stderr: io.Discard, LockPath: filepath.Join(t.TempDir(), "localcloud.lock"),
		Requires: map[string]string{"aws": "*"},
		Addons:   map[string]string{"eks": ">= 0.1, < 0.2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.Requires["localcloud-io/cluster/addon/eks"] != ">= 0.1, < 0.2" ||
		h.Requires["localcloud-io/cloud/aws/pack"] != "*" {
		t.Errorf("requires %v", h.Requires)
	}
	if len(h.Families) != 2 || h.Families[1].Type != "cluster/addon" {
		t.Errorf("families %+v", h.Families)
	}
	if _, ferr := h.FamilySet(); ferr != nil {
		t.Error(ferr)
	}
	a, err := h.Parse("cluster/addon/eks")
	if err != nil || a.String() != "ghcr.io/localcloud-io/cluster/addon/eks" {
		t.Errorf("parse: %v %v", a, err)
	}
}
