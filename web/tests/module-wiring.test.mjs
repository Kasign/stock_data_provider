import test from "node:test";
import assert from "node:assert/strict";
import { readFile, readdir } from "node:fs/promises";

// 视图模块拆分后，主入口只能通过模块实例或显式解构来使用模块能力。
// 这类"函数搬走了、调用点还写着旧名字"的问题 node --check 查不出来（语法合法），
// 单测也看不出来（断言只检查模块内部），只有在浏览器里真正跑到才会抛 ReferenceError。
// 这里用静态方式锁住：视图模块导出的名字，在主入口里要么带实例前缀，要么有本地声明。

const SRC = new URL("../src/", import.meta.url);
const VIEWS = new URL("../src/views/", import.meta.url);

async function listViewModules(dir = VIEWS) {
  const entries = await readdir(dir, { withFileTypes: true });
  const files = [];
  for (const entry of entries) {
    const child = new URL(entry.name + (entry.isDirectory() ? "/" : ""), dir);
    if (entry.isDirectory()) files.push(...await listViewModules(child));
    else if (entry.name.endsWith(".js")) files.push(child);
  }
  return files;
}

/** 去掉注释与字符串内容，保留行结构，避免把文案里的名字误判成引用。 */
function stripNonCode(source) {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, (match) => match.replace(/[^\n]/g, " "))
    .replace(/(^|[^:\\])\/\/[^\n]*/g, "$1")
    .replace(/`(?:\\.|[^`\\])*`/g, (match) => match.replace(/[^\n]/g, " ").replace(/^/, '"').replace(/$/, '"'))
    .replace(/'(?:\\.|[^'\\\n])*'/g, '""')
    .replace(/"(?:\\.|[^"\\\n])*"/g, '""');
}

/** 模块对外暴露的名字：export function 与工厂 return 对象里的键。 */
function exportedNames(source) {
  const names = new Set();
  for (const match of source.matchAll(/export\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/g)) names.add(match[1]);
  const returnBlocks = [...source.matchAll(/\n  return \{([\s\S]*?)\n  \};/g)];
  for (const block of returnBlocks) {
    for (const part of block[1].split(",")) {
      const name = part.trim().split(":")[0].trim();
      if (/^[A-Za-z_$][\w$]*$/.test(name)) names.add(name);
    }
  }
  return names;
}

/** 主入口本地声明过的名字。 */
function declaredNames(source) {
  const declared = new Set();
  for (const match of source.matchAll(/import\s*\{([^}]*)\}\s*from/g)) {
    for (const part of match[1].split(",")) {
      const name = part.trim().split(/\s+as\s+/).pop();
      if (name) declared.add(name);
    }
  }
  for (const match of source.matchAll(/\b(?:function|class)\s+([A-Za-z_$][\w$]*)/g)) declared.add(match[1]);
  for (const match of source.matchAll(/\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)/g)) declared.add(match[1]);
  for (const match of source.matchAll(/\b(?:const|let|var)\s*\{([\s\S]*?)\}\s*=/g)) {
    for (const part of match[1].split(",")) {
      const name = part.includes(":") ? part.split(":").pop().trim() : part.trim();
      const bare = name.split("=")[0].trim();
      if (/^[A-Za-z_$][\w$]*$/.test(bare)) declared.add(bare);
    }
  }
  return declared;
}

test("视图模块导出的能力在主入口都有实例前缀或本地声明", async () => {
  const appSource = await readFile(new URL("../src/app.js", import.meta.url), "utf8");
  const app = stripNonCode(appSource);
  const declared = declaredNames(app);
  const modules = await listViewModules();

  const problems = [];
  for (const file of modules) {
    const source = await readFile(file, "utf8");
    for (const name of exportedNames(source)) {
      if (declared.has(name)) continue;
      for (const match of app.matchAll(new RegExp("(?<![.\\w$])" + name + "(?![\\w$])", "g"))) {
        const line = app.slice(0, match.index).split("\n").length;
        problems.push(`${file.pathname.split("/src/")[1]}:${name} 在 app.js:${line} 被裸引用`);
      }
    }
  }
  assert.deepEqual(problems, [], "拆分后的能力必须通过模块实例调用，或显式解构后再用");
});

test("主入口引用的模块实例都已创建", async () => {
  const appSource = await readFile(new URL("../src/app.js", import.meta.url), "utf8");
  const app = stripNonCode(appSource);
  const instances = [...new Set([...app.matchAll(/([A-Za-z_$][\w$]*)\.\w+\(/g)].map((match) => match[1]))];
  const viewInstances = instances.filter((name) => /^(watchlist|research|screening)/.test(name));

  const missing = [];
  for (const name of viewInstances) {
    const created = new RegExp("(?:const|let)\\s+" + name + "\\s*=").test(app);
    if (!created) missing.push(name);
  }
  assert.deepEqual(missing, [], "视图实例必须先创建再调用");
});

test("视图模块不依赖主入口私有的常量", async () => {
  const GLOBALS = new Set(["JSON", "URL", "URLSearchParams", "Intl", "Math", "Object", "Array", "Promise", "AbortController", "Infinity", "NaN"]);
  const appSource = await readFile(new URL("../src/app.js", import.meta.url), "utf8");
  const appOnly = new Set(
    [...stripNonCode(appSource).matchAll(/^const ([A-Z][A-Z0-9_]{2,})\s*=/gm)].map((match) => match[1])
  );

  const problems = [];
  for (const file of await listViewModules()) {
    const source = stripNonCode(await readFile(file, "utf8"));
    const local = new Set([
      ...[...source.matchAll(/^\s*(?:export\s+)?const ([A-Z][A-Z0-9_]{2,})\s*=/gm)].map((match) => match[1]),
      ...[...source.matchAll(/import\s*\{([^}]*)\}/g)].flatMap((match) => match[1].split(",").map((part) => part.trim().split(/\s+as\s+/).pop()))
    ]);
    for (const match of source.matchAll(/(?<![\w.$])([A-Z][A-Z0-9_]{2,})(?![\w$])/g)) {
      const name = match[1];
      if (GLOBALS.has(name) || local.has(name)) continue;
      if (!appOnly.has(name)) continue;
      const line = source.slice(0, match.index).split("\n").length;
      problems.push(`${file.pathname.split("/src/")[1]}:${line} 引用了主入口常量 ${name}`);
    }
  }
  assert.deepEqual(problems, [], "迁移到 views 的代码必须自带用到的常量，不能依赖主入口遗留定义");
});
