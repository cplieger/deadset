type InvalidJSONValue = undefined | symbol | ((...args: unknown[]) => unknown);
type JSONValue = string | number | boolean | null | { [k: string]: JSONValue | {} } | (JSONValue | {})[];
type JSONParsed<T> = T extends { toJSON(): infer J } ? J : T extends object ? { [K in keyof T]: JSONParsed<T[K]> } : T;
type TypedResponse<T = unknown, U = number, F = string> = { _data: T; _status: U; _format: F };
type JSONRespondReturn<T, U> = Response & TypedResponse<JSONParsed<T>, U, "json">;
interface JSONRespond { <T extends JSONValue | {} | InvalidJSONValue, U extends number = number>(object: T, status?: U, headers?: Record<string, string>): JSONRespondReturn<T, U>; }
export interface Context { json: JSONRespond }
export declare const c: Context;
export declare class NextResponse<Body = unknown> extends Response { [k: symbol]: { body?: Body }; static json<JsonBody>(body: JsonBody, init?: ResponseInit): NextResponse<JsonBody>; }
export declare function debounce<A extends unknown[]>(fn: (...a: A) => void, ms: number): (...a: A) => void;
export declare function sortBy<T>(xs: readonly T[], key?: (x: T) => unknown): T[];
export declare function template(text: string): (data: object) => string;
export declare class Queue<Data = any> { constructor(name: string); add(name: string, data: Data): Promise<{ readonly data: Data }>; }
export declare class Logger { info(msg: string, meta?: { [k: string]: any }): void; child(b: Record<string, unknown>): Logger; }
export declare const logger: Logger;
export declare const http: { post<R = any>(url: string, config: { data?: any; params?: Record<string, any> }): Promise<R> };
export declare function Controller(prefix?: string): ClassDecorator;
export declare function Get(path?: string): MethodDecorator;
export interface ModuleMetadata { controllers?: (new (...args: any[]) => any)[]; providers?: any[] }
export declare function Module(m: ModuleMetadata): ClassDecorator;
export declare const NestFactory: { create(m: any): Promise<{ listen(p: number): Promise<void> }> };
export interface FastifyInstance { get(path: string, h: (req: unknown, reply: unknown) => unknown): void; route<R>(o: { url: string; handler: () => Promise<R> }): void }
export declare const app: FastifyInstance;
