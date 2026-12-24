// ==========================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// ==========================================================================

package internal

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// ConversationSummariesDao is the data access object for the table conversation_summaries.
type ConversationSummariesDao struct {
	table    string                       // table is the underlying table name of the DAO.
	group    string                       // group is the database configuration group name of the current DAO.
	columns  ConversationSummariesColumns // columns contains all the column names of Table for convenient usage.
	handlers []gdb.ModelHandler           // handlers for customized model modification.
}

// ConversationSummariesColumns defines and stores column names for the table conversation_summaries.
type ConversationSummariesColumns struct {
	ConversationId       string //
	Title                string //
	Preview              string //
	StepCount            string //
	LastModifiedTime     string //
	WorkspaceUris        string //
	Status               string //
	Source               string //
	ProjectId            string //
	AgentName            string //
	ParentConversationId string //
	NestingDepth         string //
}

// conversationSummariesColumns holds the columns for the table conversation_summaries.
var conversationSummariesColumns = ConversationSummariesColumns{
	ConversationId:       "conversation_id",
	Title:                "title",
	Preview:              "preview",
	StepCount:            "step_count",
	LastModifiedTime:     "last_modified_time",
	WorkspaceUris:        "workspace_uris",
	Status:               "status",
	Source:               "source",
	ProjectId:            "project_id",
	AgentName:            "agent_name",
	ParentConversationId: "parent_conversation_id",
	NestingDepth:         "nesting_depth",
}

// NewConversationSummariesDao creates and returns a new DAO object for table data access.
func NewConversationSummariesDao(handlers ...gdb.ModelHandler) *ConversationSummariesDao {
	return &ConversationSummariesDao{
		group:    "default",
		table:    "conversation_summaries",
		columns:  conversationSummariesColumns,
		handlers: handlers,
	}
}

// DB retrieves and returns the underlying raw database management object of the current DAO.
func (dao *ConversationSummariesDao) DB() gdb.DB {
	return g.DB(dao.group)
}

// Table returns the table name of the current DAO.
func (dao *ConversationSummariesDao) Table() string {
	return dao.table
}

// Columns returns all column names of the current DAO.
func (dao *ConversationSummariesDao) Columns() ConversationSummariesColumns {
	return dao.columns
}

// Group returns the database configuration group name of the current DAO.
func (dao *ConversationSummariesDao) Group() string {
	return dao.group
}

// Ctx creates and returns a Model for the current DAO. It automatically sets the context for the current operation.
func (dao *ConversationSummariesDao) Ctx(ctx context.Context) *gdb.Model {
	model := dao.DB().Model(dao.table)
	for _, handler := range dao.handlers {
		model = handler(model)
	}
	return model.Safe().Ctx(ctx)
}

// Transaction wraps the transaction logic using function f.
// It rolls back the transaction and returns the error if function f returns a non-nil error.
// It commits the transaction and returns nil if function f returns nil.
//
// Note: Do not commit or roll back the transaction in function f,
// as it is automatically handled by this function.
func (dao *ConversationSummariesDao) Transaction(ctx context.Context, f func(ctx context.Context, tx gdb.TX) error) (err error) {
	return dao.Ctx(ctx).Transaction(ctx, f)
}
