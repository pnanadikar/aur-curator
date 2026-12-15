package git

// shortHashLen is how many characters of a commit hash aur-curator
// shows: git log --oneline's default (#407).
const shortHashLen = 7

// ShortHash returns the first shortHashLen (7) characters of a commit hash,
// or the whole string when it is shorter. Every short hash aur-curator
// shows or writes into a message goes through it, so they all have the
// same length (#407).
func ShortHash(commit string) string {
	if len(commit) > shortHashLen {
		return commit[:shortHashLen]
	}
	return commit
}
