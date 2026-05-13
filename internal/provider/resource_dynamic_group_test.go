// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// TestAccResourceDynamicGroup_basic verifies create, plan-consistency, in-place
// update, and both import paths (resource name and email address).
//
// Dynamic group acceptance tests require a Google Workspace edition that supports
// the Cloud Identity Groups API dynamic-group feature. Guard them with:
//
//	GOOGLEWORKSPACE_DYNAMIC_GROUP_TESTS=true
func TestAccResourceDynamicGroup_basic(t *testing.T) {
	t.Parallel()

	domainName := os.Getenv("GOOGLEWORKSPACE_DOMAIN")
	if domainName == "" {
		t.Skip("GOOGLEWORKSPACE_DOMAIN needs to be set to run this test")
	}

	if os.Getenv("GOOGLEWORKSPACE_DYNAMIC_GROUP_TESTS") != "true" {
		t.Skip("GOOGLEWORKSPACE_DYNAMIC_GROUP_TESTS must be set to true to run dynamic group acceptance tests")
	}

	testGroupVals := map[string]interface{}{
		"domainName": domainName,
		"email":      fmt.Sprintf("tf-test-dynamic-%s", acctest.RandString(10)),
	}

	expectedEmail := fmt.Sprintf("%s@%s", testGroupVals["email"].(string), testGroupVals["domainName"].(string))

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			// Create and verify
			{
				Config: testAccResourceDynamicGroup_basic(testGroupVals),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "email", expectedEmail),
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "name", "tf-test-dynamic-name"),
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "query", "user.organizations.exists(org, org.department=='terraform-dynamic-group-test')"),
					resource.TestCheckResourceAttrSet("googleworkspace_dynamic_group.my-dynamic-group", "parent"),
					resource.TestCheckResourceAttrSet("googleworkspace_dynamic_group.my-dynamic-group", "id"),
					resource.TestCheckResourceAttrSet("googleworkspace_dynamic_group.my-dynamic-group", "create_time"),
				),
			},
			// Import by Cloud Identity resource name (groups/{id})
			{
				ResourceName:            "googleworkspace_dynamic_group.my-dynamic-group",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"status", "status_time"},
			},
			// Import by email address
			{
				ResourceName:            "googleworkspace_dynamic_group.my-dynamic-group",
				ImportState:             true,
				ImportStateId:           expectedEmail,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"status", "status_time"},
				ImportStateCheck: func(state []*terraform.InstanceState) error {
					if len(state) != 1 {
						return fmt.Errorf("expected 1 state after import, got %d", len(state))
					}
					id := state[0].ID
					if !strings.HasPrefix(id, "groups/") {
						return fmt.Errorf("expected imported id to have prefix 'groups/', got: %s", id)
					}
					return nil
				},
			},
			// In-place update of mutable fields
			{
				Config: testAccResourceDynamicGroup_update(testGroupVals),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "name", "tf-test-dynamic-new-name"),
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "description", "my new dynamic group description"),
					resource.TestCheckResourceAttr("googleworkspace_dynamic_group.my-dynamic-group", "query", "user.organizations.exists(org, org.department=='terraform-dynamic-group-test' || org.department=='terraform-dynamic-group-test-2')"),
				),
			},
			// Final import after update
			{
				ResourceName:            "googleworkspace_dynamic_group.my-dynamic-group",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"status", "status_time"},
			},
		},
	})
}

func testAccResourceDynamicGroup_basic(testGroupVals map[string]interface{}) string {
	return Nprintf(`
resource "googleworkspace_dynamic_group" "my-dynamic-group" {
  email       = "%{email}@%{domainName}"
  name        = "tf-test-dynamic-name"
  description = "my dynamic group description"

  query = "user.organizations.exists(org, org.department=='terraform-dynamic-group-test')"
}
`, testGroupVals)
}

func testAccResourceDynamicGroup_update(testGroupVals map[string]interface{}) string {
	return Nprintf(`
resource "googleworkspace_dynamic_group" "my-dynamic-group" {
  email       = "%{email}@%{domainName}"
  name        = "tf-test-dynamic-new-name"
  description = "my new dynamic group description"

  query = "user.organizations.exists(org, org.department=='terraform-dynamic-group-test' || org.department=='terraform-dynamic-group-test-2')"
}
`, testGroupVals)
}
