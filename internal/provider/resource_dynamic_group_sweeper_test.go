// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// This will sweep DynamicGroup resources that were left behind by failed acceptance tests.
func init() {
	resource.AddTestSweepers("DynamicGroup", &resource.Sweeper{
		Name: "DynamicGroup",
		F:    testSweepDynamicGroup,
	})
}

func testSweepDynamicGroup(region string) error {
	resourceName := "DynamicGroup"
	log.Printf("[INFO][SWEEPER_LOG] Starting sweeper for %s", resourceName)

	client, err := googleworkspaceTestClient()
	if err != nil {
		log.Printf("[INFO][SWEEPER_LOG] error getting sweeper client: %s", err)
		return err
	}

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		log.Printf("[INFO][SWEEPER_LOG] Error creating Cloud Identity service: %s", diags[0].Summary)
		return fmt.Errorf(diags[0].Summary)
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		log.Printf("[INFO][SWEEPER_LOG] Error getting Cloud Identity groups service: %s", diags[0].Summary)
		return fmt.Errorf(diags[0].Summary)
	}

	parent := cloudIdentityCustomerParent(client.Customer)
	resp, err := groupsService.List().Parent(parent).View("FULL").Context(context.Background()).Do()
	if err != nil {
		log.Printf("[INFO][SWEEPER_LOG] Error listing Cloud Identity groups: %s", err)
		return err
	}

	if len(resp.Groups) == 0 {
		log.Printf("[INFO][SWEEPER_LOG] Nothing found in response.")
		return nil
	}

	log.Printf("[INFO][SWEEPER_LOG] Found %d items in %s list response.", len(resp.Groups), resourceName)
	nonPrefixCount := 0
	for _, group := range resp.Groups {
		// Only sweep dynamic groups; skip plain Cloud Identity groups.
		if _, ok := group.Labels[dynamicGroupLabel]; !ok {
			nonPrefixCount++
			continue
		}

		email := ""
		if group.GroupKey != nil {
			email = group.GroupKey.Id
		}

		if !isSweepableTestResource(email) {
			nonPrefixCount++
			continue
		}

		op, err := groupsService.Delete(group.Name).Context(context.Background()).Do()
		if err != nil {
			log.Printf("[INFO][SWEEPER_LOG] Error deleting dynamic group %s: %s", email, err)
		} else if opErr := cloudIdentityOperationError(op); opErr != nil {
			log.Printf("[INFO][SWEEPER_LOG] Operation error deleting dynamic group %s: %s", email, opErr)
		} else {
			log.Printf("[INFO][SWEEPER_LOG] Sent delete request for %s resource: %s", resourceName, email)
		}
	}

	if nonPrefixCount > 0 {
		log.Printf("[INFO][SWEEPER_LOG] %d items without tf-test prefix remain.", nonPrefixCount)
	}

	return nil
}
