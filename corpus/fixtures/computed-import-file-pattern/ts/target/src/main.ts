declare const names: string[];

for (const name of names) {
  await import(`./plug-${name}.ts`);
  await import("./locales/" + name + ".js");
  await import(`./views/${name}/panel.ts`);
}
