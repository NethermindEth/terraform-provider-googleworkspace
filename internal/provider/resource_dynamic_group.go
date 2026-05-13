// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package googleworkspace

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"google.golang.org/api/cloudidentity/v1"
)

const dynamicGroupLabel = "cloudidentity.googleapis.com/groups.dynamic"
const groupDiscussionForumLabel = "cloudidentity.googleapis.com/groups.discussion_forum"

func resourceDynamicGroup() *schema.Resource {
	return &schema.Resource{
		// This description is used by the documentation generator and the language server.
		Description: "Dynamic Group resource manages Google Workspace dynamic groups. Dynamic groups use the " +
			"Cloud Identity Groups API and require the `https://www.googleapis.com/auth/cloud-identity.groups` " +
			"or `https://www.googleapis.com/auth/cloud-platform` client scope.",

		CreateContext: resourceDynamicGroupCreate,
		ReadContext:   resourceDynamicGroupRead,
		UpdateContext: resourceDynamicGroupUpdate,
		DeleteContext: resourceDynamicGroupDelete,

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},

		Importer: &schema.ResourceImporter{
			StateContext: resourceDynamicGroupImport,
		},

		Schema: map[string]*schema.Schema{
			"id": {
				Description: "The Cloud Identity resource name of the dynamic group, in the form `groups/{group}`.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"email": {
				Description: "The dynamic group's email address. The email must be unique.",
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
			},
			"name": {
				Description: "The dynamic group's display name.",
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
			},
			"description": {
				Description:      "An extended description to help users determine the purpose of a dynamic group.",
				Type:             schema.TypeString,
				Optional:         true,
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringLenBetween(0, 4096)),
			},
			"query": {
				Description: "The CEL query that determines the dynamic group's members. Google Workspace manages " +
					"membership automatically from this rule. Only `USER` resource queries are currently supported " +
					"by the Cloud Identity API.",
				Type:             schema.TypeString,
				Required:         true,
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringIsNotEmpty),
			},
			"parent": {
				Description: "The Cloud Identity parent resource for the group, in the form `customers/{customer_id}`. " +
					"If unset, the provider `customer_id` is used.",
				Type:             schema.TypeString,
				Optional:         true,
				Computed:         true,
				ForceNew:         true,
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringMatch(regexp.MustCompile(`^customers/[^/]+$`), "must be in the form customers/{customer_id}")),
			},
			"labels": {
				Description: "The Cloud Identity labels that apply to the group.",
				Type:        schema.TypeMap,
				Computed:    true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"status": {
				Description: "The current status of the dynamic group.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"status_time": {
				Description: "The latest time at which the dynamic group is guaranteed to be in the current status.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"create_time": {
				Description: "The time when the dynamic group was created.",
				Type:        schema.TypeString,
				Computed:    true,
			},
			"update_time": {
				Description: "The time when the dynamic group was last updated.",
				Type:        schema.TypeString,
				Computed:    true,
			},
		},
	}
}

func resourceDynamicGroupCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var diags diag.Diagnostics

	client := meta.(*apiClient)

	email := d.Get("email").(string)
	log.Printf("[DEBUG] Creating Dynamic Group %q", email)

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		return diags
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		return diags
	}

	groupObj := expandDynamicGroup(d, client.Customer)

	op, err := groupsService.Create(groupObj).InitialGroupConfig("EMPTY").Context(ctx).Do()
	if err != nil {
		return diag.FromErr(err)
	}
	if err := cloudIdentityOperationError(op); err != nil {
		return diag.FromErr(err)
	}

	err = waitForDynamicGroupByEmail(ctx, groupsService, email, d.Timeout(schema.TimeoutCreate), func(group *cloudidentity.Group) error {
		d.SetId(group.Name)
		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	log.Printf("[DEBUG] Finished creating Dynamic Group %q: %#v", d.Id(), email)

	return resourceDynamicGroupRead(ctx, d, meta)
}

func resourceDynamicGroupRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var diags diag.Diagnostics

	client := meta.(*apiClient)

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		return diags
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		return diags
	}

	group, err := groupsService.Get(d.Id()).Context(ctx).Do()
	if err != nil {
		return handleNotFoundError(err, d, d.Id())
	}

	if _, ok := group.Labels[dynamicGroupLabel]; !ok {
		return diag.Errorf("Cloud Identity group %q is not a dynamic group", d.Id())
	}

	d.Set("email", flattenDynamicGroupEmail(group))
	d.Set("name", group.DisplayName)
	d.Set("description", group.Description)
	d.Set("query", flattenDynamicGroupQuery(group))
	d.Set("parent", group.Parent)
	d.Set("labels", group.Labels)
	d.Set("create_time", group.CreateTime)
	d.Set("update_time", group.UpdateTime)

	status, statusTime := flattenDynamicGroupStatus(group)
	d.Set("status", status)
	d.Set("status_time", statusTime)

	d.SetId(group.Name)

	return diags
}

func resourceDynamicGroupUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var diags diag.Diagnostics

	client := meta.(*apiClient)

	email := d.Get("email").(string)
	log.Printf("[DEBUG] Updating Dynamic Group %q: %#v", d.Id(), email)

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		return diags
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		return diags
	}

	groupObj := cloudidentity.Group{}
	updateMasks := []string{}

	if d.HasChange("name") {
		groupObj.DisplayName = d.Get("name").(string)
		groupObj.ForceSendFields = append(groupObj.ForceSendFields, "DisplayName")
		updateMasks = append(updateMasks, "display_name")
	}

	if d.HasChange("description") {
		groupObj.Description = d.Get("description").(string)
		groupObj.ForceSendFields = append(groupObj.ForceSendFields, "Description")
		updateMasks = append(updateMasks, "description")
	}

	if d.HasChange("query") {
		groupObj.DynamicGroupMetadata = expandDynamicGroupMetadata(d.Get("query").(string))
		updateMasks = append(updateMasks, "dynamicGroupMetadata")
	}

	if len(updateMasks) == 0 {
		return resourceDynamicGroupRead(ctx, d, meta)
	}

	op, err := groupsService.Patch(d.Id(), &groupObj).UpdateMask(strings.Join(updateMasks, ",")).Context(ctx).Do()
	if err != nil {
		return diag.FromErr(err)
	}
	if err := cloudIdentityOperationError(op); err != nil {
		return diag.FromErr(err)
	}

	err = waitForDynamicGroupByEmail(ctx, groupsService, email, d.Timeout(schema.TimeoutUpdate), func(group *cloudidentity.Group) error {
		if d.HasChange("name") && group.DisplayName != d.Get("name").(string) {
			return fmt.Errorf("timed out while waiting for dynamic_group to be updated")
		}
		if d.HasChange("description") && group.Description != d.Get("description").(string) {
			return fmt.Errorf("timed out while waiting for dynamic_group to be updated")
		}
		if d.HasChange("query") && flattenDynamicGroupQuery(group) != d.Get("query").(string) {
			return fmt.Errorf("timed out while waiting for dynamic_group to be updated")
		}

		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	log.Printf("[DEBUG] Finished updating Dynamic Group %q: %#v", d.Id(), email)

	return resourceDynamicGroupRead(ctx, d, meta)
}

func resourceDynamicGroupDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	var diags diag.Diagnostics

	client := meta.(*apiClient)

	email := d.Get("email").(string)
	id := d.Id()
	log.Printf("[DEBUG] Deleting Dynamic Group %q: %#v", id, email)

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		return diags
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		return diags
	}

	op, err := groupsService.Delete(d.Id()).Context(ctx).Do()
	if err != nil {
		return handleNotFoundError(err, d, d.Id())
	}
	if err := cloudIdentityOperationError(op); err != nil {
		return diag.FromErr(err)
	}

	err = retryTimeDuration(ctx, d.Timeout(schema.TimeoutDelete), func() error {
		_, retryErr := groupsService.Get(d.Id()).Context(ctx).Do()
		if isNotFound(retryErr) {
			return nil
		}
		if retryErr != nil {
			return retryErr
		}

		return fmt.Errorf("timed out while waiting for dynamic_group to be deleted")
	})
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId("")

	log.Printf("[DEBUG] Finished deleting Dynamic Group %q: %#v", id, email)

	return diags
}

func resourceDynamicGroupImport(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if strings.HasPrefix(d.Id(), "groups/") {
		return []*schema.ResourceData{d}, nil
	}

	client := meta.(*apiClient)

	cloudIdentityService, diags := client.NewCloudIdentityService()
	if diags.HasError() {
		return nil, fmt.Errorf("%s", diags[0].Summary)
	}

	groupsService, diags := GetCloudIdentityGroupsService(cloudIdentityService)
	if diags.HasError() {
		return nil, fmt.Errorf("%s", diags[0].Summary)
	}

	name, err := lookupDynamicGroupName(ctx, groupsService, d.Id())
	if err != nil {
		return nil, err
	}

	d.SetId(name)

	return []*schema.ResourceData{d}, nil
}

func expandDynamicGroup(d *schema.ResourceData, customer string) *cloudidentity.Group {
	// The Cloud Identity API automatically adds the dynamic group label
	// (cloudidentity.googleapis.com/groups.dynamic) when DynamicGroupMetadata
	// is present. Sending it explicitly in the create request results in a 400
	// "dynamic_group label cannot be specified directly" error, so we use the
	// base discussion_forum label here and let the API manage the dynamic one.
	return &cloudidentity.Group{
		Parent:      dynamicGroupParent(d, customer),
		GroupKey:    &cloudidentity.EntityKey{Id: d.Get("email").(string)},
		DisplayName: d.Get("name").(string),
		Description: d.Get("description").(string),
		Labels: map[string]string{
			groupDiscussionForumLabel: "",
		},
		DynamicGroupMetadata: expandDynamicGroupMetadata(d.Get("query").(string)),
	}
}

func expandDynamicGroupMetadata(query string) *cloudidentity.DynamicGroupMetadata {
	return &cloudidentity.DynamicGroupMetadata{
		Queries: []*cloudidentity.DynamicGroupQuery{
			{
				ResourceType: "USER",
				Query:        query,
			},
		},
	}
}

func flattenDynamicGroupQuery(group *cloudidentity.Group) string {
	if group.DynamicGroupMetadata == nil || len(group.DynamicGroupMetadata.Queries) == 0 {
		return ""
	}

	query := group.DynamicGroupMetadata.Queries[0]
	if query == nil {
		return ""
	}

	return query.Query
}

func flattenDynamicGroupEmail(group *cloudidentity.Group) string {
	if group.GroupKey == nil {
		return ""
	}

	return group.GroupKey.Id
}

func flattenDynamicGroupStatus(group *cloudidentity.Group) (string, string) {
	if group.DynamicGroupMetadata == nil || group.DynamicGroupMetadata.Status == nil {
		return "", ""
	}

	return group.DynamicGroupMetadata.Status.Status, group.DynamicGroupMetadata.Status.StatusTime
}

func cloudIdentityCustomerParent(customer string) string {
	if strings.HasPrefix(customer, "customers/") {
		return customer
	}

	return fmt.Sprintf("customers/%s", customer)
}

func dynamicGroupParent(d *schema.ResourceData, customer string) string {
	if parent, ok := d.GetOk("parent"); ok {
		return parent.(string)
	}

	return cloudIdentityCustomerParent(customer)
}

func lookupDynamicGroupName(ctx context.Context, groupsService *cloudidentity.GroupsService, email string) (string, error) {
	resp, err := groupsService.Lookup().GroupKeyId(email).Context(ctx).Do()
	if err != nil {
		return "", err
	}

	if resp == nil || resp.Name == "" {
		return "", fmt.Errorf("no Cloud Identity group was returned for %s", email)
	}

	return resp.Name, nil
}

func waitForDynamicGroupByEmail(ctx context.Context, groupsService *cloudidentity.GroupsService, email string, timeout time.Duration, check func(*cloudidentity.Group) error) error {
	return retryTimeDuration(ctx, timeout, func() error {
		name, err := lookupDynamicGroupName(ctx, groupsService, email)
		if isNotFound(err) {
			return fmt.Errorf("timed out while waiting for dynamic_group to be returned")
		}
		if err != nil {
			return err
		}

		group, err := groupsService.Get(name).Context(ctx).Do()
		if isNotFound(err) {
			return fmt.Errorf("timed out while waiting for dynamic_group to be returned")
		}
		if err != nil {
			return err
		}

		return check(group)
	})
}

func cloudIdentityOperationError(op *cloudidentity.Operation) error {
	if op == nil || op.Error == nil {
		return nil
	}

	return fmt.Errorf("Cloud Identity operation failed with code %d: %s", op.Error.Code, op.Error.Message)
}
