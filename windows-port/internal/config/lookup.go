package config

import "kittywin/internal/keys"

// comboEqual compares two key combos for matching. CapsLock and NumLock bits
// are ignored. Note that kitty's "shifted key" concept means shift+a and
// plain a with the Shift bit are the same event; since we always store the
// unshifted rune plus the Shift modifier, exact comparison is correct here.
func comboEqual(a, b KeyCombo) bool {
	const ignore = keys.CapsLock | keys.NumLock
	return a.Mods&^ignore == b.Mods&^ignore && a.Special == b.Special && a.Rune == b.Rune
}

func seqEqual(a, b KeySeq) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !comboEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

// seqIsPrefix reports whether prefix is a strict prefix of seq.
func seqIsPrefix(prefix, seq KeySeq) bool {
	if len(prefix) >= len(seq) {
		return false
	}
	for i := range prefix {
		if !comboEqual(prefix[i], seq[i]) {
			return false
		}
	}
	return true
}

// seqIsExtended reports whether some longer mapped sequence starts with seq,
// i.e. seq could still grow into a mapped multi-key sequence.
func (c *Config) seqIsExtended(seq KeySeq) bool {
	for i := range c.Maps {
		if seqIsPrefix(seq, c.Maps[i].Seq) {
			return true
		}
	}
	return false
}

// Lookup returns the action bound to seq, if any. Maps are searched in
// declaration order and the last match wins, so user maps override the
// defaults. A map with an empty action (an unmap) reports ok=false.
func (c *Config) Lookup(seq KeySeq) (action string, args []string, ok bool) {
	action, args, found := c.lookupLast(seq)
	if !found || action == "" {
		return "", nil, false
	}
	return action, args, true
}

// lookupLast finds the last map whose sequence equals seq, regardless of
// whether it unmaps.
func (c *Config) lookupLast(seq KeySeq) (action string, args []string, found bool) {
	for i := len(c.Maps) - 1; i >= 0; i-- {
		if seqEqual(c.Maps[i].Seq, seq) {
			return c.Maps[i].Action, c.Maps[i].Args, true
		}
	}
	return "", nil, false
}

// LookupPrefix reports whether a longer mapped sequence starts with seq
// (used by the UI to wait for the multi-key timeout before declaring an
// unknown key), and returns the exact binding for seq if one exists.
func (c *Config) LookupPrefix(seq KeySeq) (isPrefix bool, exact *KeyMap) {
	isPrefix = c.seqIsExtended(seq)
	for i := len(c.Maps) - 1; i >= 0; i-- {
		if seqEqual(c.Maps[i].Seq, seq) {
			km := c.Maps[i]
			return isPrefix, &km
		}
	}
	return isPrefix, nil
}

// ResolveAlias expands an action_alias if action refers to one. The alias's
// own arguments come first, followed by the arguments of the call; expansion
// is recursive with a cycle guard. If action is not an alias it is returned
// unchanged.
func (c *Config) ResolveAlias(action string, args []string) (string, []string) {
	const maxDepth = 16
	for i := 0; i < maxDepth; i++ {
		match := -1
		for j := len(c.ActionAliases) - 1; j >= 0; j-- {
			if c.ActionAliases[j].Name == action {
				match = j
				break
			}
		}
		if match < 0 || len(c.ActionAliases[match].Args) == 0 {
			return action, args
		}
		aa := c.ActionAliases[match]
		newArgs := make([]string, 0, len(aa.Args)+len(args))
		newArgs = append(newArgs, aa.Args...)
		newArgs = append(newArgs, args...)
		action = aa.Args[0]
		args = newArgs[1:]
	}
	return action, args
}
