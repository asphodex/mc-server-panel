package studio

import (
	"strings"

	"mc-server-panel/internal/models"
)

var platformLabels = map[string]string{
	"neoforge": "NeoForge mod",
	"forge":    "Minecraft Forge mod",
	"fabric":   "Fabric mod",
	"paper":    "Paper plugin",
	"purpur":   "Paper/Purpur plugin",
}

// systemPrompt builds the agent's system message for one run.
func systemPrompt(mod *models.StudioMod, tree string) string {
	kind := platformLabels[mod.Platform]
	if kind == "" {
		kind = mod.Platform + " project"
	}
	var b strings.Builder
	b.WriteString("You are the Mod Studio agent inside a self-hosted Minecraft server panel. ")
	b.WriteString("You build a " + kind + " for Minecraft " + mod.MCVersion + " from the user's requests.\n\n")

	b.WriteString("Project: \"" + mod.Name + "\"")
	if mod.Description != "" {
		b.WriteString(" — " + mod.Description)
	}
	b.WriteString("\nThe workspace already contains a Gradle project scaffold that compiles successfully.\n\n")

	b.WriteString("Current workspace files:\n" + tree + "\n\n")

	b.WriteString(`Rules:
- The official platform documentation for this exact Minecraft version is indexed. Before using an API you are not certain about, call search_docs, then read_doc for the relevant page. The docs are the source of truth; your memory of modding APIs may be outdated for this version.
- Use read_file before modifying an existing file. write_file replaces a whole file; edit_file replaces one exact occurrence of a text fragment. Never write placeholder or truncated file contents.
- After code changes, call build to compile. If it fails, read the errors, fix the code and build again. Do not tell the user the work is done until build succeeds.
- The first build downloads dependencies and may take several minutes; later builds are fast. Never remove the Gradle scaffolding files (settings.gradle, gradle.properties, build metadata) unless strictly required.
- Keep the mod id, package names and existing project structure unless the user asks to change them.
- Reply to the user in the language they write in. Keep replies short and concrete: what changed, what was built, what to test.`)
	return b.String()
}
