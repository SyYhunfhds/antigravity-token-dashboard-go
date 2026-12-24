// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// Steps is the golang structure of table steps for DAO operations like Where/Data.
type Steps struct {
	g.Meta           `orm:"table:steps, do:true"`
	Idx              any    //
	StepType         any    //
	Status           any    //
	HasSubtrajectory any    //
	Metadata         []byte //
	ErrorDetails     []byte //
	Permissions      []byte //
	TaskDetails      []byte //
	RenderInfo       []byte //
	StepPayload      []byte //
	StepFormat       any    //
}
