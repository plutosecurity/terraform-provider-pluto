# Changelog

## 0.2.0 (Unreleased)

### Breaking changes

- `pluto_policy` takes one JSON `definition`.
- The 0.1 resource is now `pluto_policy_legacy`. Move existing resources with
  `moved { from = pluto_policy.<name>  to = pluto_policy_legacy.<name> }` (Terraform 1.8 or later).

### Added

- `pluto_policy_uncovered_tools` data source.

## 0.1.2

### Added

- `pluto_policy` resource: create, read, update, delete and import Pluto policies
  (`name`, `category`, `policy_type`, `enforcement_tool`, `tools`, `targeted_scopes`,
  `description`, `custom_message`, `enabled`, `notify_end_user`).
- `pluto_policy.condition_groups`: select what a Browser Extension, IDE Extensions or Packages
  policy applies to by tag, risk level or name, in place of `tools`. `enforcement_tool` is
  optional when the groups name the integrations.
- `pluto_policy.auto_update`: re-apply the policy when what its conditions match changes.
- `pluto_tag` data source: look up a tag's ID by name.

### Fixed

- A policy saved disabled because its integration is not connected applies with a warning,
  and shows as drift until it can be enabled, instead of failing the apply.
- A policy is removed from state only when Pluto no longer has it, not while it reports
  `deleting`, which it also does for a few seconds after its conditions change.
