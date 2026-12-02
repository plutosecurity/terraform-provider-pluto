# Warn in `terraform plan` when the policy could block a tool that nothing blocks yet,
# such as an AI browser added to Pluto's catalog since the policy was written. A check
# block warns without failing the plan.
data "pluto_policy_uncovered_tools" "ai_browsers" {
  policy_id = pluto_policy.ai_browsers.id
}

check "ai_browsers_cover_every_tool" {
  assert {
    condition     = length(data.pluto_policy_uncovered_tools.ai_browsers.tools) == 0
    error_message = "Not blocked yet: ${join(", ", data.pluto_policy_uncovered_tools.ai_browsers.tools[*].name)}"
  }
}
