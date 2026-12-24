// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// GenMetadata is the golang structure of table gen_metadata for DAO operations like Where/Data.
type GenMetadata struct {
	g.Meta `orm:"table:gen_metadata, do:true"`
	Idx    any    //
	Data   []byte //
	Size   any    //
}
