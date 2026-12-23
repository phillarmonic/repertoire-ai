package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// PlanArtifacts classifies every project artifact install and stale removal
// without writing anything, so a known conflict is reported before the skill
// copy is touched.
func PlanArtifacts(
	resolved ResolvedSkill,
	targets []Target,
	projectRoot string,
	previous []state.LockArtifact,
	force bool,
) ([]SkillCopyPlan, error) {
	type desiredArtifact struct {
		destination string
		mode        string
	}
	installations := deduplicateMarkdownInstallations(artifactInstallations(resolved, targets))
	desired := map[string]desiredArtifact{}
	for _, installation := range installations {
		artifact := installation.artifact
		key := artifactKey(installation.targetName, artifact.ID)
		if _, duplicate := desired[key]; duplicate {
			return nil, fmt.Errorf("artifact id %q is repeated for target %s", artifact.ID, installation.targetName)
		}
		destination, err := safeArtifactDestination(projectRoot, artifact.Destination)
		if err != nil {
			return nil, fmt.Errorf("install artifact %q: %w", artifact.ID, err)
		}
		desired[key] = desiredArtifact{destination: destination, mode: artifact.Mode}
	}

	previousByKey := map[string]state.LockArtifact{}
	var stale []state.LockArtifact
	for _, artifact := range previous {
		key := artifactKey(artifact.Target, artifact.ID)
		next, retained := desired[key]
		if !retained || next.destination != artifact.Destination || next.mode != artifact.Mode {
			stale = append(stale, artifact)
			continue
		}
		previousByKey[key] = artifact
	}

	plans := make([]SkillCopyPlan, 0, len(stale)+len(installations))
	for _, artifact := range stale {
		destination, err := validateLockedDestination(projectRoot, artifact.Destination)
		if err != nil {
			return nil, fmt.Errorf("remove artifact %q: %w", artifact.ID, err)
		}
		action, reason := classifyRemoveArtifact(destination, artifact, force)
		plan := SkillCopyPlan{Skill: resolved.Name, Target: artifact.Target, Path: destination, Action: action}
		if reason != nil {
			wrapped := fmt.Errorf("remove artifact %q for %s: %w", artifact.ID, artifact.Target, reason)
			if !isPlanRefusal(action) {
				return nil, wrapped
			}
			plan.Err = wrapped
		}
		plans = append(plans, plan)
	}

	for _, installation := range installations {
		artifact := installation.artifact
		targetName := installation.targetName
		destination, err := safeArtifactDestination(projectRoot, artifact.Destination)
		if err != nil {
			return nil, fmt.Errorf("install artifact %q: %w", artifact.ID, err)
		}
		previousArtifact, hadPrevious := previousByKey[artifactKey(targetName, artifact.ID)]
		action, reason := classifyInstallArtifact(
			resolved.Name,
			artifact,
			targetName,
			destination,
			previousArtifact,
			hadPrevious,
			force,
		)
		plan := SkillCopyPlan{Skill: resolved.Name, Target: targetName, Path: destination, Action: action}
		if reason != nil {
			wrapped := fmt.Errorf("install artifact %q for %s: %w", artifact.ID, targetName, reason)
			if !isPlanRefusal(action) {
				return nil, wrapped
			}
			plan.Err = wrapped
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func isPlanRefusal(action SkillCopyAction) bool {
	return action == SkillCopyRefuseModified || action == SkillCopyRefuseUnmanaged
}

func classifyInstallArtifact(
	skillName string,
	artifact ResolvedArtifact,
	targetName, destination string,
	previous state.LockArtifact,
	hadPrevious, force bool,
) (SkillCopyAction, error) {
	switch artifact.Mode {
	case state.ArtifactModeCopy:
		if _, err := os.Lstat(destination); err == nil {
			currentDigest, digestErr := DigestFile(destination)
			managed := digestErr == nil && hadPrevious &&
				previous.Mode == state.ArtifactModeCopy && currentDigest == previous.Digest
			if !managed && !force {
				action := SkillCopyRefuseUnmanaged
				if hadPrevious {
					action = SkillCopyRefuseModified
				}
				return action, errors.New("destination is unmanaged or locally modified; use --force to replace it")
			}
			return SkillCopyReplace, nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		return SkillCopyInstall, nil

	case state.ArtifactModeMarkdownSection:
		if _, err := os.ReadFile(artifact.SourcePath); err != nil {
			return "", err
		}
		existing, err := readOptionalFile(destination)
		if err != nil {
			return "", err
		}
		start, end := artifactMarkers(skillName, targetName, artifact.ID)
		current, found, err := markedSection(existing, start, end)
		if err != nil {
			return "", err
		}
		if found && hadPrevious && previous.Mode == state.ArtifactModeMarkdownSection &&
			digestBytes(current) != previous.Digest && !force {
			return SkillCopyRefuseModified, errors.New("managed Markdown section is locally modified; use --force")
		}
		if found {
			return SkillCopyReplace, nil
		}
		return SkillCopyInstall, nil

	case state.ArtifactModeJSONMerge:
		source, err := os.ReadFile(artifact.SourcePath)
		if err != nil {
			return "", err
		}
		fragment, _, err := decodeJSONObject(source)
		if err != nil {
			return "", fmt.Errorf("source: %w", err)
		}
		existingBytes, err := readOptionalFile(destination)
		if err != nil {
			return "", err
		}
		existing := map[string]any{}
		if len(bytes.TrimSpace(existingBytes)) > 0 {
			if unmarshalErr := json.Unmarshal(existingBytes, &existing); unmarshalErr != nil {
				return "", fmt.Errorf("decode destination JSON: %w", unmarshalErr)
			}
		}
		if hadPrevious && len(previous.ManagedJSON) > 0 && len(bytes.TrimSpace(existingBytes)) > 0 {
			oldFragment, _, decodeErr := decodeJSONObject(previous.ManagedJSON)
			if decodeErr != nil {
				return "", fmt.Errorf("decode previous managed JSON: %w", decodeErr)
			}
			if !jsonFragmentMatches(existing, oldFragment) && !force {
				return SkillCopyRefuseModified, errors.New("managed JSON entries are locally modified; use --force")
			}
			return SkillCopyReplace, nil
		}
		if jsonFragmentConflicts(existing, fragment) && !force {
			return SkillCopyRefuseUnmanaged, errors.New("JSON destination contains conflicting unmanaged entries; use --force")
		}
		if len(bytes.TrimSpace(existingBytes)) > 0 {
			return SkillCopyReplace, nil
		}
		return SkillCopyInstall, nil

	default:
		return "", fmt.Errorf("unknown artifact mode %q", artifact.Mode)
	}
}

func classifyRemoveArtifact(destination string, artifact state.LockArtifact, force bool) (SkillCopyAction, error) {
	switch artifact.Mode {
	case state.ArtifactModeCopy:
		if _, err := os.Lstat(destination); os.IsNotExist(err) {
			return SkillCopySkip, nil
		} else if err != nil {
			return "", err
		}
		digest, err := DigestFile(destination)
		if (err != nil || digest != artifact.Digest) && !force {
			return SkillCopyRefuseModified, errors.New("destination is locally modified; use --force")
		}
		return SkillCopyRemove, nil

	case state.ArtifactModeMarkdownSection:
		existing, err := readOptionalFile(destination)
		if err != nil || existing == nil {
			return SkillCopySkip, err
		}
		start, end := artifactMarkersFromLock(artifact)
		current, found, err := markedSection(existing, start, end)
		if err != nil {
			return "", err
		}
		if !found {
			return SkillCopySkip, nil
		}
		if digestBytes(current) != artifact.Digest && !force {
			return SkillCopyRefuseModified, errors.New("managed Markdown section is locally modified; use --force")
		}
		if artifact.MarkdownSeparator != "" {
			if artifact.MarkdownSeparator != "\n" && artifact.MarkdownSeparator != "\n\n" {
				return "", errors.New("managed Markdown separator is invalid")
			}
			startIndex := bytes.Index(existing, []byte(start))
			if startIndex > 0 && !bytes.HasSuffix(existing[:startIndex], []byte(artifact.MarkdownSeparator)) && !force {
				return SkillCopyRefuseModified, errors.New("managed Markdown separator is locally modified; use --force")
			}
		}
		return SkillCopyRemove, nil

	case state.ArtifactModeJSONMerge:
		existingBytes, err := readOptionalFile(destination)
		if err != nil || existingBytes == nil {
			return SkillCopySkip, err
		}
		existing, _, err := decodeJSONObject(existingBytes)
		if err != nil {
			return "", fmt.Errorf("decode destination JSON: %w", err)
		}
		fragment, _, err := decodeJSONObject(artifact.ManagedJSON)
		if err != nil {
			return "", fmt.Errorf("decode managed JSON: %w", err)
		}
		if !jsonFragmentMatches(existing, fragment) && !force {
			return SkillCopyRefuseModified, errors.New("managed JSON entries are locally modified; use --force")
		}
		return SkillCopyRemove, nil

	default:
		return "", fmt.Errorf("unknown artifact mode %q", artifact.Mode)
	}
}
