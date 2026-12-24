// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// Profile is the golang structure of table profile for DAO operations like Where/Data.
type Profile struct {
	g.Meta    `orm:"table:profile, do:true"`
	Slot      any //
	Secret    any //
	Nickname  any //
	Color     any //
	TeamGroup any //
}
