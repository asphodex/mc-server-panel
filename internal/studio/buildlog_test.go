package studio

import (
	"os"
	"strings"
	"testing"
)

func TestSummarizeDecompileKilled(t *testing.T) {
	b, err := os.ReadFile("testdata/decompile-killed.log")
	if err != nil {
		t.Skip("no fixture")
	}
	got := summarizeBuildLog(string(b))
	if !strings.Contains(got, "environmental") {
		t.Errorf("environmental failure not flagged:\n%s", got)
	}
	if !strings.Contains(got, "STUDIO_BUILD_MEMORY") {
		t.Errorf("actionable memory hint missing:\n%s", got)
	}
	if !strings.Contains(got, "createMinecraftArtifacts") {
		t.Errorf("failed task missing:\n%s", got)
	}
	if strings.Contains(got, "at org.gradle") {
		t.Errorf("stack frames leaked into summary:\n%s", got)
	}
	t.Logf("summary:\n%s", got)
}

func TestSummarizeCompileError(t *testing.T) {
	log := `> Task :compileJava FAILED
/work/src/main/java/com/mcpanel/x/Foo.java:42: error: cannot find symbol
        target.dropp(stack, true, false);
              ^
  symbol:   method dropp(ItemStack,boolean,boolean)
1 error

FAILURE: Build failed with an exception.

* What went wrong:
Execution failed for task ':compileJava'.
> Compilation failed; see the compiler error output for details.

* Try:
> Run with --info option
BUILD FAILED in 12s`
	got := summarizeBuildLog(log)
	if !strings.Contains(got, "Compilation errors:") || !strings.Contains(got, "cannot find symbol") {
		t.Errorf("compile error not surfaced:\n%s", got)
	}
	if strings.Contains(got, "environmental") {
		t.Errorf("compile error wrongly flagged environmental:\n%s", got)
	}
	if !strings.Contains(got, ":compileJava FAILED") {
		t.Errorf("failed task missing:\n%s", got)
	}
	t.Logf("summary:\n%s", got)
}
