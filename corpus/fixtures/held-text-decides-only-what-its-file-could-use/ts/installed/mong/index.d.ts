export interface Options {
  uri?: string;
}
export interface Factory {
  create(): Options;
}
export declare function Module(given: { imports: object[] }): ClassDecorator;
export declare function register(given: { useClass: new () => Factory }): object;
