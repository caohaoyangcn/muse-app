import { describe, expect, it } from "vitest";

import { makeVideo } from "../test/fixtures";
import { planActorTabGroups, toggleCollapsedActorGroup } from "./tabGroups";

describe("toggleCollapsedActorGroup", () => {
  it("changes only the selected group's collapse state", () => {
    const initially = new Set(["水野あかり"]);

    const both = toggleCollapsedActorGroup(initially, "白石みなみ");
    expect([...both]).toEqual(["水野あかり", "白石みなみ"]);

    const mioOnly = toggleCollapsedActorGroup(both, "白石みなみ");
    expect([...mioOnly]).toEqual(["水野あかり"]);
  });
});

describe("planActorTabGroups", () => {
  it("creates groups only for actors whose page has been opened", () => {
    const first = makeVideo({ id: 1, actors: ["水野あかり", "白石みなみ"] });
    const second = makeVideo({ id: 2, actors: ["白石みなみ"] });

    const plan = planActorTabGroups({
      detailTabs: [first, second],
      groupActors: ["水野あかり"],
      activeActor: "水野あかり",
    });

    expect(plan.groups.map((group) => group.id)).toEqual(["水野あかり"]);
    expect(plan.groups[0]?.tabs.map((tab) => tab.id)).toEqual([1]);
    expect(plan.groups[0]?.actorPageActive).toBe(true);
    expect(plan.ungrouped.map((tab) => tab.id)).toEqual([2]);
  });

  it("creates a group when an actor page opens without pre-registration", () => {
    const film = makeVideo({ id: 1, actors: ["水野あかり"] });

    const plan = planActorTabGroups({
      detailTabs: [film],
      groupActors: [],
      activeActor: "水野あかり",
    });

    expect(plan.groups).toEqual([
      { id: "水野あかり", label: "水野あかり", tabs: [film], actorPageActive: true },
    ]);
  });

  it("puts a shared film into every matching actor group", () => {
    const shared = makeVideo({ id: 1, actors: ["水野あかり", "白石みなみ"] });
    const firstOnly = makeVideo({ id: 2, actors: ["水野あかり"] });
    const secondOnly = makeVideo({ id: 3, actors: ["白石みなみ"] });

    const plan = planActorTabGroups({
      detailTabs: [shared, firstOnly, secondOnly],
      groupActors: ["水野あかり", "白石みなみ"],
      activeActor: "水野あかり",
    });

    expect(plan.groups.map((group) => [group.id, group.tabs.map((tab) => tab.id)])).toEqual([
      ["水野あかり", [1, 2]],
      ["白石みなみ", [1, 3]],
    ]);
    expect(plan.ungrouped).toEqual([]);
  });

  it("keeps a group after its actor page closes while films remain", () => {
    const film = makeVideo({ id: 1, actors: ["水野あかり"] });

    const plan = planActorTabGroups({
      detailTabs: [film],
      groupActors: ["水野あかり"],
      activeActor: null,
    });

    expect(plan.groups).toEqual([
      { id: "水野あかり", label: "水野あかり", tabs: [film], actorPageActive: false },
    ]);
  });

  it("drops a group after its actor page closes with no films left", () => {
    const other = makeVideo({ id: 1, actors: ["白石みなみ"] });

    const plan = planActorTabGroups({
      detailTabs: [other],
      groupActors: ["水野あかり"],
      activeActor: null,
    });

    expect(plan.groups).toEqual([]);
    expect(plan.ungrouped).toEqual([other]);
  });

  it("keeps an empty group visible while its actor page is open", () => {
    const plan = planActorTabGroups({
      detailTabs: [],
      groupActors: ["水野あかり"],
      activeActor: "水野あかり",
    });

    expect(plan.groups).toEqual([
      { id: "水野あかり", label: "水野あかり", tabs: [], actorPageActive: true },
    ]);
  });

  it("keeps trigger order for groups and detail order for films", () => {
    const first = makeVideo({ id: 10, actors: ["水野あかり", "白石みなみ"] });
    const second = makeVideo({ id: 20, actors: ["水野あかり", "白石みなみ"] });

    const plan = planActorTabGroups({
      detailTabs: [first, second],
      groupActors: ["白石みなみ", " 水野あかり ", "白石みなみ"],
      activeActor: "白石みなみ",
    });

    expect(plan.groups.map((group) => group.id)).toEqual(["白石みなみ", "水野あかり"]);
    expect(plan.groups.map((group) => group.tabs.map((tab) => tab.id))).toEqual([
      [10, 20],
      [10, 20],
    ]);
  });
});
