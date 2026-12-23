package enforcer

import "strconv"

// RoleSubject returns the Casbin subject key for a role ID.
func RoleSubject(roleID uint64) string {
	return "role:" + strconv.FormatUint(roleID, 10)
}
