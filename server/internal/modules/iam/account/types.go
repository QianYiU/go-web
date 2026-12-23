package account

import (
	"strconv"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/accessview"
)

type Registration struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Credential is internal to authentication. An unknown account returns
// pgx.ErrNoRows so login can do the same verification work with a dummy hash.
type Credential struct {
	ID           int64
	Username     string
	Status       int32
	PasswordHash string `json:"-"`
}

type Profile struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Username    string `json:"username"`
	Nickname    string `json:"nickname,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	Gender      int32  `json:"gender"`
	DeptID      string `json:"deptId,omitempty"`
	Status      int32  `json:"status"`
	Remark      string `json:"remark,omitempty"`
	LastLoginAt string `json:"lastLoginAt,omitempty"`
	LastLoginIP string `json:"lastLoginIp,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

func ProfileFromUser(u db.User) Profile {
	const iso = "2006-01-02T15:04:05.000Z"
	p := Profile{
		ID: strconv.FormatInt(u.ID, 10), Email: u.Email, Username: u.Username, Nickname: u.Nickname.String,
		Phone: u.Phone.String, Avatar: u.Avatar.String, Gender: u.Gender, Status: u.Status,
		Remark: u.Remark.String, LastLoginIP: u.LastLoginIp.String,
		CreatedAt: u.CreatedAt.Time.UTC().Format(iso), UpdatedAt: u.UpdatedAt.Time.UTC().Format(iso),
	}
	if u.DeptID.Valid {
		p.DeptID = strconv.FormatInt(u.DeptID.Int64, 10)
	}
	if u.LastLoginAt.Valid {
		p.LastLoginAt = u.LastLoginAt.Time.UTC().Format(iso)
	}
	return p
}

type ProfileWithAccess struct {
	Profile
	accessview.Relations
}

type UpdateProfileInput struct {
	Email, Username, Nickname, Phone, Avatar *string
	Gender                                   *int32
}
