package studio

import (
	"fmt"
	"regexp"
	"strings"
)

var modIDClean = regexp.MustCompile(`[^a-z0-9_]+`)

// ModID derives a valid NeoForge/Forge mod id from a display name.
func ModID(name string) string {
	id := strings.ToLower(strings.TrimSpace(name))
	id = modIDClean.ReplaceAllString(id, "_")
	id = strings.Trim(id, "_")
	if id == "" || id[0] >= '0' && id[0] <= '9' {
		id = "mod_" + id
	}
	if len(id) > 60 {
		id = id[:60]
	}
	return id
}

// TemplateParams parameterize a fresh project template.
type TemplateParams struct {
	ModID      string
	Name       string
	MCVersion  string
	NeoVersion string // resolved NeoForge build, e.g. "21.1.77"
}

// ScaffoldNeoForge writes a minimal ModDevGradle project that builds green.
func (w *Workspace) ScaffoldNeoForge(id string, p TemplateParams) error {
	pkg := "com.mcpanel." + p.ModID
	pkgDir := "src/main/java/com/mcpanel/" + p.ModID
	className := classNameOf(p.ModID)

	// NeoForge versions like 21.1.77 -> the [21.1,) dependency range.
	neoRange := "[" + p.NeoVersion + ",)"
	if i := strings.LastIndexByte(p.NeoVersion, '.'); i > 0 {
		neoRange = "[" + p.NeoVersion[:i] + ",)"
	}

	files := map[string]string{
		"settings.gradle": `pluginManagement {
    repositories {
        gradlePluginPortal()
        maven { url = 'https://maven.neoforged.net/releases' }
    }
}
plugins {
    id 'org.gradle.toolchains.foojay-resolver-convention' version '0.8.0'
}

rootProject.name = '` + p.ModID + `'
`,
		"gradle.properties": `org.gradle.jvmargs=-Xmx2G
org.gradle.daemon=false
org.gradle.parallel=true
org.gradle.caching=true

mod_id=` + p.ModID + `
mod_version=1.0.0
mod_group_id=com.mcpanel.` + p.ModID + `
neo_version=` + p.NeoVersion + `
`,
		"build.gradle": `plugins {
    id 'java-library'
    id 'net.neoforged.moddev' version '2.0.107'
}

version = project.mod_version
group = project.mod_group_id

base { archivesName = project.mod_id }

java.toolchain.languageVersion = JavaLanguageVersion.of(21)

repositories {
    mavenCentral()
}

neoForge {
    version = project.neo_version

    mods {
        "${project.mod_id}" {
            sourceSet(sourceSets.main)
        }
    }
}
`,
		"src/main/resources/META-INF/neoforge.mods.toml": `modLoader="javafml"
loaderVersion="[4,)"
license="All Rights Reserved"

[[mods]]
modId="` + p.ModID + `"
version="1.0.0"
displayName="` + tomlEscape(p.Name) + `"
description='''Built with MC Panel Mod Studio.'''

[[dependencies.` + p.ModID + `]]
modId="neoforge"
type="required"
versionRange="` + neoRange + `"
ordering="NONE"
side="BOTH"

[[dependencies.` + p.ModID + `]]
modId="minecraft"
type="required"
versionRange="[` + p.MCVersion + `,)"
ordering="NONE"
side="BOTH"
`,
		pkgDir + "/" + className + ".java": `package ` + pkg + `;

import net.neoforged.bus.api.IEventBus;
import net.neoforged.fml.common.Mod;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

@Mod(` + className + `.MODID)
public class ` + className + ` {
    public static final String MODID = "` + p.ModID + `";
    public static final Logger LOGGER = LoggerFactory.getLogger(` + className + `.class);

    public ` + className + `(IEventBus modEventBus) {
        LOGGER.info("` + tomlEscape(p.Name) + ` loaded");
    }
}
`,
	}

	for path, content := range files {
		if err := w.WriteFile(id, path, content); err != nil {
			return fmt.Errorf("scaffold %s: %w", path, err)
		}
	}
	return nil
}

// classNameOf turns a mod id into a Java class name (my_mod -> MyMod).
func classNameOf(modID string) string {
	var b strings.Builder
	up := true
	for _, r := range modID {
		if r == '_' {
			up = true
			continue
		}
		if up && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		up = false
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "StudioMod"
	}
	return b.String()
}

func tomlEscape(s string) string {
	return strings.NewReplacer(`"`, `\"`, `\`, `\\`).Replace(s)
}
