// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package pack_test

import (
	"testing"

	"github.com/blairham/plugin-registry/address"
	"github.com/blairham/plugin-registry/family"

	"github.com/localcloud-io/localcloud/pack"
)

func TestEachCloudHasItsOwnValidFamily(t *testing.T) {
	aws, gcp := pack.Family("aws"), pack.Family("gcp")
	for _, f := range []family.Family{aws, gcp} {
		if err := f.Validate(); err != nil {
			t.Errorf("%s: %v", f.Name, err)
		}
	}
	if _, err := family.NewSet(aws, gcp); err != nil {
		t.Errorf("two clouds' families cannot be registered together: %v", err)
	}
	if aws.Type != "cloud/aws" || aws.Cookie.Value != "aws" || aws.Cookie.Key != pack.CookieKey {
		t.Errorf("aws family = %+v", aws)
	}
}

func TestAddressParsesAsTheFamilysType(t *testing.T) {
	a, err := address.Parse("ghcr.io/"+pack.Address("localcloud-io", "aws"), address.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	if a.String() != "ghcr.io/localcloud-io/cloud/aws/pack" {
		t.Errorf("address = %s", a)
	}
}

func TestValidCloud(t *testing.T) {
	for _, ok := range []string{"aws", "gcp", "azure", "my-cloud2"} {
		if err := pack.ValidCloud(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "AWS", "2cloud", "a--b", "a/b", "-a"} {
		if pack.ValidCloud(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestInfoHelpers(t *testing.T) {
	info := pack.Info{Services: []pack.Service{{Name: "a", Default: true}, {Name: "b"}, {Name: "c", Default: true}}}
	if got := info.Defaults(); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Errorf("Defaults() = %v", got)
	}
	if !info.Offers("b") || info.Offers("z") {
		t.Error("Offers is wrong")
	}
	st := pack.Status{Services: []pack.ServiceStatus{{Name: "a"}, {Name: "c"}}}
	if got := st.Names(); len(got) != 2 || got[1] != "c" {
		t.Errorf("Names() = %v", got)
	}
}
