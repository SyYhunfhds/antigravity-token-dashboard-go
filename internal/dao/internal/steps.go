// ==========================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// ==========================================================================

package internal

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// StepsDao is the data access object for the table steps.
type StepsDao struct {
	table    string             // table is the underlying table name of the DAO.
	group    string             // group is the database configuration group name of the current DAO.
	columns  StepsColumns       // columns contains all the column names of Table for convenient usage.
	handlers []gdb.ModelHandler // handlers for customized model modification.
}

// StepsColumns defines and stores column names for the table steps.
type StepsColumns struct {
	Idx              string //
	StepType         string //
	Status           string //
	HasSubtrajectory string //
	Metadata         string //
	ErrorDetails     string //
	Permissions      string //
	TaskDetails      string //
	RenderInfo       string //
	StepPayload      string //
	StepFormat       string //
}

// stepsColumns holds the columns for the table steps.
var stepsColumns = StepsColumns{
	Idx:              "idx",
	StepType:         "step_type",
	Status:           "status",
	HasSubtrajectory: "has_subtrajectory",
	Metadata:         "metadata",
	ErrorDetails:     "error_details",
	Permissions:      "permissions",
	TaskDetails:      "task_details",
	RenderInfo:       "render_info",
	StepPayload:      "step_payload",
	StepFormat:       "step_format",
}

// NewStepsDao creates and returns a new DAO object for table data access.
func NewStepsDao(handlers ...gdb.ModelHandler) *StepsDao {
	return &StepsDao{
		group:    "default",
		table:    "steps",
		columns:  stepsColumns,
		handlers: handlers,
	}
}

// DB retrieves and returns the underlying raw database management object of the current DAO.
func (dao *StepsDao) DB() gdb.DB {
	return g.DB(dao.group)
}

// Table returns the table name of the current DAO.
func (dao *StepsDao) Table() string {
	return dao.table
}

// Columns returns all column names of the current DAO.
func (dao *StepsDao) Columns() StepsColumns {
	return dao.columns
}

// Group returns the database configuration group name of the current DAO.
func (dao *StepsDao) Group() string {
	return dao.group
}

// Ctx creates and returns a Model for the current DAO. It automatically sets the context for the current operation.
func (dao *StepsDao) Ctx(ctx context.Context) *gdb.Model {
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
func (dao *StepsDao) Transaction(ctx context.Context, f func(ctx context.Context, tx gdb.TX) error) (err error) {
	return dao.Ctx(ctx).Transaction(ctx, f)
}
