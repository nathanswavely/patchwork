package model

// ActsAsInstanceAdmin reports whether this account may use the instance
// admin role right now. A suspended admin keeps the role on the row, so a
// suspension can be lifted without re-promoting, but none of what the role
// opens: AdminRequired already refuses them, and every handler that waves an
// instance admin through asks this rather than reading Role alone.
func (u *User) ActsAsInstanceAdmin() bool {
	return u != nil && u.Role == "admin" && u.SuspendedAt == nil
}
