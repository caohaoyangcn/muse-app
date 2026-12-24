import type { Video } from "../types";

/** One actor-triggered workspace tab group. */
export interface ActorTabGroupPlan {
  /** Canonical actor name; also the key for the session's collapse state. */
  id: string;
  label: string;
  tabs: Video[];
  /** True while the actor's own page is the active workspace view. */
  actorPageActive: boolean;
}

export interface ActorTabPlan {
  groups: ActorTabGroupPlan[];
  /** Video tabs that do not belong to a retained actor group, in strip order. */
  ungrouped: Video[];
}

export interface ActorTabPlanInput {
  detailTabs: Video[];
  /** Actors whose groups were created, in the order their pages were opened. */
  groupActors: string[];
  /** Actor page currently shown, which keeps an empty group visible. */
  activeActor: string | null;
}

/** Flip one group's collapse state without touching any other group. */
export function toggleCollapsedActorGroup(
  collapsed: ReadonlySet<string>,
  groupID: string,
): Set<string> {
  const next = new Set(collapsed);
  if (next.has(groupID)) next.delete(groupID);
  else next.add(groupID);
  return next;
}

function normalizeNames(names: readonly string[]): string[] {
  const seen = new Set<string>();
  const ordered: string[] = [];
  for (const raw of Array.isArray(names) ? names : []) {
    if (typeof raw !== "string") continue;
    const name = raw.trim();
    if (!name || seen.has(name)) continue;
    seen.add(name);
    ordered.push(name);
  }
  return ordered;
}

/**
 * Builds the actor groups shown in the workspace tab strip.
 *
 * Opening an actor page creates that actor's group. A group keeps every open
 * film whose cast includes the actor, so a film performed by several actors
 * appears in each of their groups. Actor pages are not tabs and never appear
 * in the strip. Once the page is left, a group remains only while it still
 * holds at least one film; the active page keeps an empty group visible at
 * `0 部`.
 *
 * Groups follow the order in which their actors were first triggered. Films
 * keep the detail-tab order inside every group and in the ungrouped tail. The
 * cast arrives as canonical names from the shared read model, so actor merges
 * are already applied.
 */
export function planActorTabGroups({
  detailTabs,
  groupActors,
  activeActor,
}: ActorTabPlanInput): ActorTabPlan {
  const castByID = new Map<number, Set<string>>();
  for (const tab of detailTabs) {
    const seen = new Set<string>();
    // Be defensive about older/partial payloads: actors is an array in the API
    // contract, but a null/absent field must not break the strip.
    for (const raw of Array.isArray(tab.actors) ? tab.actors : []) {
      const name = typeof raw === "string" ? raw.trim() : "";
      if (name) seen.add(name);
    }
    castByID.set(tab.id, seen);
  }

  const pageActors = new Set(normalizeNames(activeActor ? [activeActor] : []));
  const triggered = normalizeNames([
    ...groupActors,
    ...(activeActor ? [activeActor] : []),
  ]);
  const groups: ActorTabGroupPlan[] = [];
  const groupedVideoIDs = new Set<number>();

  for (const actor of triggered) {
    const tabs = detailTabs.filter((tab) => castByID.get(tab.id)?.has(actor));
    const actorPageActive = pageActors.has(actor);
    if (!actorPageActive && tabs.length === 0) continue;
    for (const tab of tabs) groupedVideoIDs.add(tab.id);
    groups.push({ id: actor, label: actor, tabs, actorPageActive });
  }

  return {
    groups,
    ungrouped: detailTabs.filter((tab) => !groupedVideoIDs.has(tab.id)),
  };
}
