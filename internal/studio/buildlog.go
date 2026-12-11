package studio

import (
	"strings"
)

// environmentalMarkers identify failures that no code change can fix: the
// sandbox could not fetch a dependency. Telling the agent explicitly stops it
// from "fixing" perfectly good code and re-running long builds.
var environmentalMarkers = []string{
	"Could not resolve", "Could not GET", "Could not get resource",
	"Connection refused", "Connection timed out", "UnknownHostException",
	"peer shut down incorrectly", "No such host is known",
	"Read timed out", "Network is unreachable",
}

// summarizeBuildLog extracts what actually explains a failure — compile errors,
// failed tasks and Gradle's "What went wrong" chain — from a log dominated by
// stack frames. Feeding the raw tail to the model hides the cause: Gradle
// prints the diagnosis first and hundreds of frames after it.
func summarizeBuildLog(log string) string {
	lines := strings.Split(log, "\n")

	var compileErrors, failedTasks, whatWentWrong []string
	inWrong := false
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		trimmed := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(trimmed, "at ") || strings.HasPrefix(trimmed, "... "):
			continue // stack frame noise
		case strings.HasPrefix(ln, "* What went wrong:"):
			inWrong = true
			continue
		case strings.HasPrefix(ln, "* Try:"), strings.HasPrefix(ln, "* Get more help"),
			strings.HasPrefix(ln, "* Exception is:"), strings.HasPrefix(ln, "BUILD FAILED"):
			inWrong = false
		}
		if inWrong && trimmed != "" && len(whatWentWrong) < 20 {
			whatWentWrong = append(whatWentWrong, trimmed)
			continue
		}
		if strings.Contains(ln, ": error:") || strings.Contains(ln, "error: ") {
			if len(compileErrors) < 30 {
				compileErrors = append(compileErrors, trimmed)
				// javac follows an error with the offending source line, a
				// caret and often a "symbol:"/"location:" hint — that context
				// is what makes the error fixable.
				for j := i + 1; j < len(lines) && j <= i+4; j++ {
					next := strings.TrimSpace(lines[j])
					if next == "" || strings.Contains(lines[j], ": error:") ||
						strings.HasPrefix(next, "> Task") {
						break
					}
					compileErrors = append(compileErrors, "    "+next)
					i = j
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "> Task ") && strings.HasSuffix(trimmed, "FAILED") {
			failedTasks = append(failedTasks, trimmed)
		}
	}

	var b strings.Builder
	if len(compileErrors) > 0 {
		b.WriteString("Compilation errors:\n" + strings.Join(compileErrors, "\n") + "\n\n")
	}
	if len(failedTasks) > 0 {
		b.WriteString("Failed tasks: " + strings.Join(failedTasks, ", ") + "\n\n")
	}
	if len(whatWentWrong) > 0 {
		b.WriteString("Gradle diagnosis:\n" + strings.Join(whatWentWrong, "\n") + "\n\n")
	}

	if len(compileErrors) == 0 {
		switch {
		case isResourceFailure(log):
			b.WriteString("NOTE: this failure is environmental — the Minecraft decompile step " +
				"(which runs before your code is compiled) was killed, almost always for lack of " +
				"memory in the build sandbox. It is NOT caused by the mod source code. " +
				"Do not change code and do not rebuild; tell the user to raise STUDIO_BUILD_MEMORY " +
				"(the first build of an MC version needs about 5g; later builds of that version " +
				"reuse the cache and fit in 2g) and try again.\n\n")
		case isEnvironmental(log):
			b.WriteString("NOTE: this failure is environmental — the build could not download a " +
				"dependency (network/maven outage). It is NOT caused by the mod source code. " +
				"Do not change code to work around it and do not rebuild repeatedly; " +
				"report the problem to the user instead.\n\n")
		}
	}
	return b.String()
}

// isResourceFailure recognizes the Minecraft setup step being killed — the
// decompiler dying without a Java exception is the signature of an OOM kill,
// and it happens long before the mod's own sources are compiled.
func isResourceFailure(log string) bool {
	return strings.Contains(log, "Node action for decompile failed") ||
		(strings.Contains(log, ":createMinecraftArtifacts FAILED") &&
			strings.Contains(log, "finished with non-zero exit value"))
}

// isEnvironmental reports whether the failure looks like a dependency download
// problem rather than a code problem.
func isEnvironmental(log string) bool {
	for _, m := range environmentalMarkers {
		if strings.Contains(log, m) {
			return true
		}
	}
	return false
}
