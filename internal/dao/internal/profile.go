// ==========================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// ==========================================================================

package internal

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// ProfileDao is the data access object for the table profile.
type ProfileDao struct {
	table    string             // table is the underlying table name of the DAO.
	group    string             // group is the database configuration group name of the current DAO.
	columns  ProfileColumns     // columns contains all the column names of Table for convenient usage.
	handlers []gdb.ModelHandler // handlers for customized model modification.
}

// ProfileColumns defines and stores column names for the table profile.
type ProfileColumns struct {
	Slot      string //
	Secret    string //
	Nickname  string //
	Color     string //
	TeamGroup string //
}

// profileColumns holds the columns for the table profile.
var profileColumns = ProfileColumns{
	Slot:      "slot",
	Secret:    "secret",
	Nickname:  "nickname",
	Color:     "color",
	TeamGroup: "team_group",
}

// NewProfileDao creates and returns a new DAO object for table data access.
func NewProfileDao(handlers ...gdb.ModelHandler) *ProfileDao {
	return &ProfileDao{
		group:    "default",
		table:    "profile",
		columns:  profileColumns,
		handlers: handlers,
	}
}

// DB retrieves and returns the underlying raw database management object of the current DAO.
func (dao *ProfileDao) DB() gdb.DB {
	return g.DB(dao.group)
}

// Table returns the table name of the current DAO.
func (dao *ProfileDao) Table() string {
	return dao.table
}

// Columns returns all column names of the current DAO.
func (dao *ProfileDao) Columns() ProfileColumns {
	return dao.columns
}

// Group returns the database configuration group name of the current DAO.
func (dao *ProfileDao) Group() string {
	return dao.group
}

// Ctx creates and returns a Model for the current DAO. It automatically sets the context for the current operation.
func (dao *ProfileDao) Ctx(ctx context.Context) *gdb.Model {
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
func (dao *ProfileDao) Transaction(ctx context.Context, f func(ctx context.Context, tx gdb.TX) error) (err error) {
	return dao.Ctx(ctx).Transaction(ctx, f)
}
