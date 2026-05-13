# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: MPL-2.0

resource "googleworkspace_dynamic_group" "engineering" {
  email       = "engineering@example.com"
  name        = "Engineering"
  description = "Automatically managed Engineering dynamic group"

  query = "user.organizations.exists(org, org.department=='Engineering')"
}
