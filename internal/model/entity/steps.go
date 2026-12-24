// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package entity

// Steps is the golang structure for table steps.
type Steps struct {
	Idx              int     `json:"idx"               orm:"idx"               description:""` //
	StepType         int     `json:"step_type"         orm:"step_type"         description:""` //
	Status           int     `json:"status"            orm:"status"            description:""` //
	HasSubtrajectory float64 `json:"has_subtrajectory" orm:"has_subtrajectory" description:""` //
	Metadata         []byte  `json:"metadata"          orm:"metadata"          description:""` //
	ErrorDetails     []byte  `json:"error_details"     orm:"error_details"     description:""` //
	Permissions      []byte  `json:"permissions"       orm:"permissions"       description:""` //
	TaskDetails      []byte  `json:"task_details"      orm:"task_details"      description:""` //
	RenderInfo       []byte  `json:"render_info"       orm:"render_info"       description:""` //
	StepPayload      []byte  `json:"step_payload"      orm:"step_payload"      description:""` //
	StepFormat       int     `json:"step_format"       orm:"step_format"       description:""` //
}
