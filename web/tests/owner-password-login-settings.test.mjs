import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const read = name => readFile(path.join(webRoot, name), "utf8");

test("密码登录开关必须通过显式保存提交服务端", async () => {
  const [html, app] = await Promise.all([read("index.html"), read("src/app.js")]);
  assert.match(html, /<form[^>]+id="owner-password-login-settings-form"/);
  assert.match(html, /id="owner-password-login-enabled"[^>]*type="checkbox"/);
  assert.match(html, /id="owner-password-login-save-button"[^>]*type="submit"[^>]*hidden/);
  assert.match(html, /id="owner-enable-password"/);
  assert.match(html, /id="owner-enable-password-confirm"/);
  assert.match(app, /\$\("#owner-password-login-enabled"\)\?\.addEventListener\("change"/);
  assert.match(app, /\$\("#owner-password-login-settings-form"\)\?\.addEventListener\("submit"/);
  assert.match(app, /setOwnerPasswordLogin\(state\.settings, enabled, enabled \? password : ""\)/);
  assert.match(app, /state\.ownerPasswordLoginDraftEnabled = state\.ownerPasswordLoginEnabled/);
  assert.match(app, /state\.ownerPasswordLoginDraftEnabled === state\.ownerPasswordLoginEnabled/);
});

test("重新开启密码登录必须提供两次一致的新密码", async () => {
  const app = await read("src/app.js");
  assert.match(app, /if \(enabled && password !== confirmation\)/);
  assert.match(app, /if \(enablePassword\) enablePassword\.required = needsNewPassword/);
  assert.match(app, /if \(enablePasswordConfirm\) enablePasswordConfirm\.required = needsNewPassword/);
});
