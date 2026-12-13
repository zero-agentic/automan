// Lint codes: the stable identifiers of every diagnostic Lint reports.

package lint

// Code identifies a diagnostic; the UI shows localized text by it.
type Code string

// Flow fields.
const (
	CodeBadVersion   Code = "bad_version"
	CodeMissingName  Code = "missing_name"
	CodeBadPlatform  Code = "bad_platform"
	CodeBadTransport Code = "bad_transport"
	CodeNoSteps      Code = "no_steps"
)

// Preflight and popups.
const (
	CodeBadOnDirty             Code = "bad_on_dirty"
	CodePreflightTeardownEmpty Code = "preflight_teardown_empty"
	CodePopupNoName            Code = "popup_no_name"
	CodePopupNoTarget          Code = "popup_no_target"
	CodePopupBadAction         Code = "popup_bad_action"
)

// Step fields and payloads.
const (
	CodeStepNoID          Code = "step_no_id"
	CodeDupStepID         Code = "dup_step_id"
	CodeBadStepKind       Code = "bad_step_kind"
	CodeBadMismatchPolicy Code = "bad_mismatch_policy"
	CodeBadFailurePolicy  Code = "bad_failure_policy"
	CodeBadRetries        Code = "bad_retries"
	CodeDisjointApps      Code = "disjoint_apps"
	CodeMissingGoal       Code = "missing_goal"
	CodeMissingHandoff    Code = "missing_handoff"
	CodeMissingAction     Code = "missing_action"
	CodeMissingBatch      Code = "missing_batch"
	CodeUnknownOp         Code = "unknown_op"
	CodeOpMissingField    Code = "op_missing_field"
	CodeOpBadValue        Code = "op_bad_value"
	CodeOpTwoConditions   Code = "op_two_conditions"
	CodeBadCheckKind      Code = "bad_check_kind"
	CodeCheckMissingField Code = "check_missing_field"
)

// Risk warnings.
const (
	CodeMissingTeardown    Code = "missing_teardown"
	CodeProxyWithoutUSB    Code = "proxy_without_usb"
	CodeBlockedAppConflict Code = "blocked_app_conflict"
	CodeSensitiveNoVerify  Code = "sensitive_no_verify"
)
