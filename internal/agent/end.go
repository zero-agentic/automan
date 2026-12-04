package agent

// Reason says why a Run ended.
type Reason string

const (
	// Terminated: a tool said Terminate.
	Terminated Reason = "terminated"
	// Idle: the model wrote to the person and nothing more was to be done
	// (Decision.Stop, or no FollowUp left). The model's last words are the
	// last message of Messages.
	Idle Reason = "idle"
	// Aborted: the context of Run was done.
	Aborted Reason = "aborted"
	// Steps, Time, Cost: the limit was reached.
	Steps Reason = "steps"
	Time  Reason = "time"
	Cost  Reason = "cost"
	// Refused: the model declined (llm.StopReasonRefused).
	Refused Reason = "refused"
	// Failed: Key or the request returned an error (End.Err), or another Run was
	// going.
	Failed Reason = "failed"
)

// End is how a Run ended.
type End struct {
	Reason Reason
	// Err is the error behind Failed (a request's error is returned as it is,
	// *llm.APIError included, so that errors.As finds it), and the
	// context's error behind Aborted; nil for the rest.
	Err error
}
