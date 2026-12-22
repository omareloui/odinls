package user

// Actor is the authenticated user performing an action. It's satisfied by the
// JWT access claims (which can't be imported here without an import cycle).
type Actor interface {
	ActorID() string
	ActorRole() RoleEnum
}

// canManage reports whether actor may manage target: themselves, or (as an
// admin) users ranked below them. Super admins manage everyone.
func canManage(actor Actor, target *User) bool {
	if actor == nil || target == nil {
		return false
	}
	if actor.ActorID() == target.ID {
		return true
	}
	role := actor.ActorRole()
	return role.IsSuperAdmin() || (role.IsAdmin() && target.Role < role)
}

// canManageCraftsman reports whether actor may set or unset target's
// craftsman info (e.g. the hourly rate): admins only, within canManage.
func canManageCraftsman(actor Actor, target *User) bool {
	return actor != nil && actor.ActorRole().IsAdmin() && canManage(actor, target)
}
