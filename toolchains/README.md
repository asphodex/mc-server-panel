# Toolchain caches

Prewarmed build caches for Mod Studio, one bundle per platform + Minecraft
version, named `<platform>-<mcVersion>.tar.gz` (e.g. `neoforge-1.21.1.tar.gz`).

The first build of a Minecraft version decompiles the game: minutes of CPU and
several GB of RAM. A bundle carries that work, so a machine that cannot afford
the decompile never has to do it.

- **Where**: this directory by default; change with `STUDIO_CACHE_DIR`.
- **Creating one**: build any mod for that version on a machine with ~5 GB free,
  then Studio → Toolchain caches → *Export current cache as bundle*.
- **Using one**: put the bundle in this directory (it travels with the project,
  or upload it in the UI). The next build for that platform + version applies it
  automatically — the decompile step is skipped and builds take seconds.

Bundles are large binaries and are not committed to git.
