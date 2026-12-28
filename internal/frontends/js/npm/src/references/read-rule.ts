import type { Node, SourceFile } from "@typescript/native/ast";
import type { AliasChains } from "../alias-chain.ts";
import type { Inventory } from "../inventory.ts";
import type { Position } from "../position.ts";
import type { Resolution } from "../references.ts";
import type { ProjectView } from "../session.ts";

/** Where the walk offered a read rule one node: the file, and the declaration enclosing the node. */
interface ReadSite {
  readonly file: SourceFile;
  readonly from: string;
}

/** What a read rule reads its answers through, after the walk of every file of the side. */
export interface ReadContext<Brand> {
  readonly project: ProjectView<Brand>;
  readonly held: Inventory;
  readonly chains: AliasChains;
}

/**
 * One read a rule makes: a use of the declaration `to` by `from` at a node of a walked file, or
 * at a declaration's own position in it.
 */
export interface Read {
  readonly from: string;
  readonly to: string;
  readonly file: SourceFile;
  readonly at: Node | Position;
  readonly use: "read" | "write";
  readonly via: Resolution;
  /** A read a rule counts as production code's whoever writes it. */
  readonly production?: true;
  /** `Reference.namespace`: a judged read of a module, reaching no export by itself. */
  readonly namespace?: true;
}

/** One pass of one read rule over the files of one side: it collects while the walk offers nodes, then reads. */
interface ReadRuleRun {
  visit(node: Node, site: ReadSite): void;
  reads<Brand>(context: ReadContext<Brand>): readonly Read[];
}

/** One rule of the references pages that reads declarations no name node names. */
export interface ReadRule {
  start(): ReadRuleRun;
}
