import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";

// CSS 物理拆分后，测试必须按 index.html 的加载顺序读取所有样式表。
// 顺序即级联顺序；这里不重排、不去重，只做与浏览器一致的拼接。
const html = await readFile(new URL("../index.html", import.meta.url), "utf8");
const linkPattern = /<link\s+rel="stylesheet"\s+href="\/([^"?]+\.css)(?:\?v=([0-9a-f]{10}))?"/g;

export const cssManifest = [...html.matchAll(linkPattern)].map((match) => ({
  file: match[1],
  version: match[2] ?? null,
  href: match[0]
}));

export const cssSources = await Promise.all(
  cssManifest.map((entry) => readFile(new URL(`../${entry.file}`, import.meta.url), "utf8"))
);

export const cssBundle = cssSources.join("\n");

export const cssVersion = (source) => createHash("sha1").update(source).digest("hex").slice(0, 10);

// bundle hash 包含文件顺序，避免仅交换文件顺序时版本号不变。
export const cssBundleVersion = () => cssVersion(
  cssManifest.map((entry) => entry.file).join("\n") + "\n" + cssBundle
);
