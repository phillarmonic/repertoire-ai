package state

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Version is a parsed semantic version. Prerelease is empty for a release.
type Version struct {
	Prerelease string
	Major      int
	Minor      int
	Patch      int
}

var errInvalidSemver = errors.New("must be a semantic version such as 1.2.3")

var semanticVersionPattern = regexp.MustCompile(
	`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`,
)

// ParseVersion parses MAJOR.MINOR.PATCH with an optional prerelease and build
// metadata. A leading v is accepted because release tags carry one.
func ParseVersion(text string) (Version, error) {
	match := semanticVersionPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return Version{}, errInvalidSemver
	}
	numbers := [3]int{}
	for index := range numbers {
		number, err := strconv.Atoi(match[index+1])
		if err != nil {
			return Version{}, errInvalidSemver
		}
		numbers[index] = number
	}
	return Version{Major: numbers[0], Minor: numbers[1], Patch: numbers[2], Prerelease: match[4]}, nil
}

// Compare returns -1, 0, or 1 when v sorts before, with, or after other.
func (v Version) Compare(other Version) int {
	for _, pair := range [][2]int{
		{v.Major, other.Major},
		{v.Minor, other.Minor},
		{v.Patch, other.Patch},
	} {
		switch {
		case pair[0] < pair[1]:
			return -1
		case pair[0] > pair[1]:
			return 1
		}
	}
	return comparePrerelease(v.Prerelease, other.Prerelease)
}

// comparePrerelease orders identifiers the way semver does: a release sorts
// after its prereleases, numeric identifiers compare as numbers, and a numeric
// identifier sorts before an alphanumeric one.
func comparePrerelease(left, right string) int {
	switch {
	case left == right:
		return 0
	case left == "":
		return 1
	case right == "":
		return -1
	}
	leftParts := strings.Split(left, ".")
	rightParts := strings.Split(right, ".")
	for index := 0; index < len(leftParts) && index < len(rightParts); index++ {
		if comparison := comparePrereleaseIdentifier(leftParts[index], rightParts[index]); comparison != 0 {
			return comparison
		}
	}
	switch {
	case len(leftParts) < len(rightParts):
		return -1
	case len(leftParts) > len(rightParts):
		return 1
	}
	return 0
}

func comparePrereleaseIdentifier(left, right string) int {
	leftNumber, leftErr := strconv.Atoi(left)
	rightNumber, rightErr := strconv.Atoi(right)
	switch {
	case leftErr == nil && rightErr == nil:
		switch {
		case leftNumber < rightNumber:
			return -1
		case leftNumber > rightNumber:
			return 1
		}
		return 0
	case leftErr == nil:
		return -1
	case rightErr == nil:
		return 1
	}
	return strings.Compare(left, right)
}
