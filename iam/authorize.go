package iam

import "github.com/baby-hero-404/gocore/stderr"

// Subject returns the policy subject for id: its first role, or its ID when it has no roles.
func Subject(id Identity) string {
	if len(id.Roles) > 0 {
		return id.Roles[0]
	}
	return id.ID
}

// Authorize reports whether id may perform act on obj. It enforces sub first and, when denied,
// falls back to each of the identity's other roles. An enforcer error is returned unless a role allows.
func Authorize(enforcer Enforcer, id Identity, sub, obj, act string) (bool, error) {
	if enforcer == nil {
		return false, stderr.NewInternal("casbin enforcer is not configured")
	}
	allowed, err := enforcer.Enforce(sub, obj, act)
	if err != nil {
		return false, stderr.Wrap(stderr.CodeInternal, err, "policy enforcement error")
	}
	if allowed {
		return true, nil
	}
	var firstErr error
	for _, role := range id.Roles {
		if role == sub {
			continue
		}
		allowed, err := enforcer.Enforce(role, obj, act)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if allowed {
			return true, nil
		}
	}
	if firstErr != nil {
		return false, stderr.Wrap(stderr.CodeInternal, firstErr, "policy enforcement error")
	}
	return false, nil
}
