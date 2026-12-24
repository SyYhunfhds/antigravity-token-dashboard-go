// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// ConversationSummaries is the golang structure of table conversation_summaries for DAO operations like Where/Data.
type ConversationSummaries struct {
	g.Meta               `orm:"table:conversation_summaries, do:true"`
	ConversationId       any //
	Title                any //
	Preview              any //
	StepCount            any //
	LastModifiedTime     any //
	WorkspaceUris        any //
	Status               any //
	Source               any //
	ProjectId            any //
	AgentName            any //
	ParentConversationId any //
	NestingDepth         any //
}
