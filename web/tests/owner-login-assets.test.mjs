import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const readWebFile = name => readFile(path.join(webRoot, name), "utf8");

test("Owner 登录遮罩样式必须随 Nginx 镜像发布", async () => {
  const [html, dockerfile, css] = await Promise.all([
    readWebFile("index.html"),
    readWebFile("Dockerfile"),
    readWebFile("owner-login.css")
  ]);
  assert.match(html, /href="\/owner-login\.css\?v=[^"]+"/, "页面必须引用独立登录样式");
  assert.match(dockerfile, /COPY\s+owner-login\.css\s+\/usr\/share\/nginx\/html\/owner-login\.css/, "Docker 镜像必须复制登录样式");
  assert.match(css, /\.owner-login-gate\s*\{[^}]*position:\s*fixed/s, "登录容器必须覆盖视口");
  assert.match(css, /\.owner-login-gate\s*\{[^}]*inset:\s*0/s, "登录容器必须贴合视口四边");
});
