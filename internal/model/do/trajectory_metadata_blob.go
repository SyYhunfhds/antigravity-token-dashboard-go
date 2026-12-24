// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// TrajectoryMetadataBlob is the golang structure of table trajectory_metadata_blob for DAO operations like Where/Data.
type TrajectoryMetadataBlob struct {
	g.Meta `orm:"table:trajectory_metadata_blob, do:true"`
	Id     any    //
	Data   []byte //
}
