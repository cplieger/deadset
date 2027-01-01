export interface Runner { run(): void }
export interface Envelope { readonly current: Runner }
