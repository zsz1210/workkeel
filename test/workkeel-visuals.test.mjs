import assert from "node:assert/strict";
import fs from "node:fs/promises";
import test from "node:test";
import { generatedDiagrams } from "../scripts/generate-workkeel-diagrams.mjs";

test("each README exposes the workflow with a responsive figure and architecture docs show core and optional parts", async () => {
  for (const file of ["README.md", "README.zh-TW.md", "README.ja.md"]) {
    const markdown = await fs.readFile(new URL(`../${file}`, import.meta.url), "utf8");
    const pictures = [...markdown.matchAll(/<picture\b[^>]*>([\s\S]*?)<\/picture>/g)].map((match) => match[1]);
    const desktop = "docs/assets/workkeel-workflow.svg";
    const mobile = "docs/assets/workkeel-workflow-mobile.svg";
    const picture = pictures.find((body) => body.includes(`src="${desktop}"`));
    assert.ok(picture, `${file} must display the workflow, not just ship an unused asset`);
    assert.ok(picture.includes(`srcset="${mobile}"`), `${file}: narrow-screen workflow`);
    assert.match(picture, /media="\(max-width: 640px\)"/);
    assert.match(picture, /<img\b[^>]*\balt="[^"]+"/);
    for (const asset of [desktop, mobile]) {
      const svg = await fs.readFile(new URL(`../${asset}`, import.meta.url), "utf8");
      assert.match(svg, /<svg\b[^>]*viewBox=/, `${file}: usable ${asset}`);
    }
  }
  const architecture = await fs.readFile(new URL("../docs/concepts/architecture.md", import.meta.url), "utf8");
  assert.match(architecture, /!\[[^\]]+\]\(\.\.\/assets\/workkeel-core-optional\.svg\)/);
});

test("committed explanatory diagrams match their dependency-free source", async () => {
  for (const [name, expected] of Object.entries(generatedDiagrams())) {
    const actual = await fs.readFile(new URL(`../docs/assets/${name}`, import.meta.url), "utf8");
    assert.equal(actual, expected, name);
    assert.match(actual, /<title id="title">/);
    assert.match(actual, /<desc id="desc">/);
    assert.doesNotMatch(actual, /<script\b|<foreignObject\b|(?:href|src)\s*=\s*["'](?!#)/i);
  }
});

test("offline flow explorer declares isolation and simulates the current native task lifecycle", async () => {
  const html = await fs.readFile(new URL("../docs/assets/workkeel-flow.html", import.meta.url), "utf8");
  assert.match(html, /connect-src 'none'/);
  assert.doesNotMatch(html, /\b(?:fetch|XMLHttpRequest|WebSocket|EventSource)\s*\(|<script[^>]+src=/);
  for (const state of ["intake", "build", "test", "release_gate", "done"]) assert.ok(html.includes(`data-state="${state}"`));
  for (const scenario of ["native", "rework", "cancelled"]) assert.ok(html.includes(`<option value="${scenario}"`), scenario);
  for (const command of ["task new", "task claim", "task handoff", "task review", "task rework", "task close", "task cancel"]) assert.ok(html.includes(`'${command}'`), command);
  for (const node of ["claim", "work", "handoff"]) assert.ok(html.includes(`data-node="${node}"`), node);
  // The graph runner was removed in 2.0.0 and must not be presented as current behavior.
  assert.doesNotMatch(html, /graph|Luna|\bSol\b|awaiting-approval|checkpoint|run-state/i);
  assert.match(html, /data-zh="[^"]*[\u4e00-\u9fff]/);
  assert.match(html, /prefers-reduced-motion/);
  assert.match(html, /aria-live="polite"/);
});
