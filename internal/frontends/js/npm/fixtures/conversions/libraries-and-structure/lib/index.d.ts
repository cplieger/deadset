export interface SendOptions { url: string; body?: any; json?: unknown }
export declare function send(options: SendOptions): Promise<string>;
export declare class Reply<Body = unknown> extends Response { static json<JsonBody>(body: JsonBody, init?: ResponseInit): Reply<JsonBody>; }
export interface Ctx { json<T>(object: T, status?: number): Response & { readonly _data: T }; }
export declare const ctx: Ctx;
export declare function data<T>(value: T, init?: number): { readonly body: string; readonly type?: T };
export declare function label(x: { toString(): string }): string;
export declare class Table<Row extends object> { constructor(options: { rows: Row[] }); print(): string; }
export declare function chart(options: { series: { name: string; data: unknown[] }[] }): string;
