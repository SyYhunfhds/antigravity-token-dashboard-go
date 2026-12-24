// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package entity

import (
	"time"
)

// ConversationSummaries is the golang structure for table conversation_summaries.
type ConversationSummaries struct {
	ConversationId       string    `json:"conversation_id"        orm:"conversation_id"        description:""` //
	Title                string    `json:"title"                  orm:"title"                  description:""` //
	Preview              string    `json:"preview"                orm:"preview"                description:""` //
	StepCount            int       `json:"step_count"             orm:"step_count"             description:""` //
	LastModifiedTime     time.Time `json:"last_modified_time"     orm:"last_modified_time"     description:""` //
	WorkspaceUris        string    `json:"workspace_uris"         orm:"workspace_uris"         description:""` //
	Status               string    `json:"status"                 orm:"status"                 description:""` //
	Source               string    `json:"source"                 orm:"source"                 description:""` //
	ProjectId            string    `json:"project_id"             orm:"project_id"             description:""` //
	AgentName            string    `json:"agent_name"             orm:"agent_name"             description:""` //
	ParentConversationId string    `json:"parent_conversation_id" orm:"parent_conversation_id" description:""` //
	NestingDepth         int       `json:"nesting_depth"          orm:"nesting_depth"          description:""` //
}
