// Prints the license (and NOTICE) text of every npm package in KubeBound's web UI (runtime packages only;
// build tools such as Vite and TypeScript are not shipped). Used by the Dockerfile, run in the web/ folder
// after `npm ci`. Stops the build when a package has neither a license file nor a license name.
import { readdirSync, readFileSync } from "node:fs";

// 1. The runtime packages: package-lock.json entries not marked as build-only ("dev").
const lock = JSON.parse(readFileSync("package-lock.json", "utf8"));
const packages = Object.entries(lock.packages).filter(([path, info]) => path !== "" && !info.dev && !info.devOptional);

// 2. For each package: its name and version, then its license and NOTICE files.
for (const [path, info] of packages) {
  const name = path.split("node_modules/").pop();
  const files = readdirSync(path).filter((f) => /^(licen[cs]e|copying|notice|ofl)/i.test(f));
  if (files.length === 0 && !info.license) {
    console.error(`no license for npm package ${name}`);
    process.exit(1);
  }
  console.log("=".repeat(80));
  console.log(`${name} ${info.version} (npm package, ${info.license ?? "see below"})`);
  console.log("=".repeat(80));
  for (const f of files) console.log(readFileSync(`${path}/${f}`, "utf8"));
  if (files.length === 0) {
    // No license file in the package: name the license, its author and its source, from the package's own metadata.
    const meta = JSON.parse(readFileSync(`${path}/package.json`, "utf8"));
    const author = typeof meta.author === "string" ? meta.author : meta.author?.name;
    const source = typeof meta.repository === "string" ? meta.repository : meta.repository?.url;
    console.log(`License: ${info.license}. Copyright: ${author ?? "the package's authors"}. Source: ${source ?? meta.homepage ?? "npm"}\n`);
  }
}
