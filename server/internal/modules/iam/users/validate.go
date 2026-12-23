package users

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/shared/adminform"
)

type UpdateInput struct {
	account.UpdateProfileInput
	DeptID *int64
	Status *int32
	Remark *string
}

func (in *UpdateInput) UnmarshalJSON(data []byte) error {
	var fields adminform.Object
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	dept, err := fields.ParentID("deptId")
	if err != nil {
		return err
	}
	status, err := fields.Int("status", 0, 1)
	if err != nil {
		return err
	}
	remark, err := fields.String("remark")
	if err != nil {
		return err
	}
	delete(fields, "deptId")
	delete(fields, "status")
	delete(fields, "remark")
	profile, err := account.DecodeProfileFields(fields)
	if err != nil {
		return err
	}
	*in = UpdateInput{UpdateProfileInput: profile, DeptID: dept, Status: status, Remark: remark}
	return nil
}

func (in UpdateInput) apply(row db.User) (db.UsersUpdateParams, error) {
	profile, err := in.Apply(row)
	if err != nil {
		return db.UsersUpdateParams{}, err
	}
	fields := db.UsersUpdateParams{ID: row.ID, Email: profile.Email, Username: profile.Username,
		Nickname: profile.Nickname, Phone: profile.Phone, Avatar: profile.Avatar, Gender: profile.Gender,
		DeptID: row.DeptID, Status: row.Status, Remark: row.Remark}
	if in.DeptID != nil {
		fields.DeptID = pgtype.Int8{Int64: *in.DeptID, Valid: *in.DeptID != 0}
	}
	if in.Status != nil {
		fields.Status = *in.Status
	}
	if in.Remark != nil && *in.Remark != "" {
		if strings.ContainsRune(*in.Remark, 0) {
			return db.UsersUpdateParams{}, adminform.Invalid("remark", "Invalid text")
		}
		fields.Remark = pgtype.Text{String: *in.Remark, Valid: true}
	}
	return fields, nil
}

func (in UpdateInput) auditDetail() map[string]any {
	detail := make(map[string]any)
	if in.Status != nil {
		detail["status"] = *in.Status
	}
	if in.DeptID != nil {
		detail["deptId"] = nil
		if *in.DeptID != 0 {
			detail["deptId"] = strconv.FormatInt(*in.DeptID, 10)
		}
	}
	return detail
}
