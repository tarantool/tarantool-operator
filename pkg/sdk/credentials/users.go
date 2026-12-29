package credentials

import (
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ExtraUsersFromSpec maps portal credential users into SDK runtime form.
func ExtraUsersFromSpec(users map[string]commonv1.CredentialUserSpec) []sdktypes.CredentialUser {
	if len(users) == 0 {
		return nil
	}
	out := make([]sdktypes.CredentialUser, 0, len(users))
	for name, u := range users {
		cu := sdktypes.CredentialUser{Name: name, Roles: append([]string(nil), u.Roles...)}
		if ref := u.PasswordSecretRef; ref != nil {
			cu.PasswordSecretName = ref.Name
			cu.PasswordSecretKey = ref.Key
		}
		if len(u.Privileges) > 0 {
			cu.Privileges = make([]sdktypes.CredentialPrivilege, 0, len(u.Privileges))
			for _, p := range u.Privileges {
				cp := sdktypes.CredentialPrivilege{
					Permissions: append([]string(nil), p.Permissions...),
					Spaces:      append([]string(nil), p.Spaces...),
				}
				if p.Universe != nil {
					v := *p.Universe
					cp.Universe = &v
				}
				cu.Privileges = append(cu.Privileges, cp)
			}
		}
		out = append(out, cu)
	}
	return out
}
