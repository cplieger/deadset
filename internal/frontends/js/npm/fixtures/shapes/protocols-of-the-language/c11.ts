import { ran } from "./ran.ts";
// a class handed to a registry that calls lifecycle names
class HTMLElementish11 { readonly tag = "x"; }
class Card11 extends HTMLElementish11 { connectedCallback(): void { ran("Card11.connectedCallback"); } }
const reg11 = new Map<string, new () => HTMLElementish11>();
function upgrade11(n: string): void { const C = reg11.get(n); if (C === undefined) { return; } const e = new C(); if ("connectedCallback" in e && typeof e.connectedCallback === "function") { e.connectedCallback(); } }
export function run(): void { reg11.set("x-card", Card11); upgrade11("x-card"); }
