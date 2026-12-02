# Changelog

## 0.2.0 (Unreleased)

### Breaking changes

- `pluto_policy` now takes one `definition`: the policy as JSON, in the shape the dashboard's policy
  editor reads and writes. Every policy type the editor saves can be managed, including MCPs, Skills
  and Runtime Enforcement. Pluto validates the definition with the editor's own rules and decides
  whether a stored policy matches it; the provider passes it through unchanged.
- The 0.1 resource is now `pluto_policy_legacy`, unchanged. To keep a 0.1 policy, rename its resource
  and add `moved { from = pluto_policy.<name>  to = pluto_policy_legacy.<name> }` (Terraform 1.8 or later).

### Added

- `pluto_policy_uncovered_tools` data source: the tools a policy could block that no enabled policy
  enforces yet, such as one added to Pluto's catalog since the policy was written. Pair it with a
  `check` block to see them as a warning in `terraform plan`.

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
