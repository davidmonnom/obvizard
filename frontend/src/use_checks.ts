import { useEffect, useCallback, useRef, useState, useSyncExternalStore } from "react";
import { StorageService } from "../bindings/obvizard/internal/app";
import type { SavedReview } from "../bindings/obvizard/internal/app";
import { draftKey, restoreDrafts, type Draft } from "./lib/drafts";
import { ReviewQueue } from "./lib/reviews";
import {
    filterCounts,
    filterOf,
    groupDrafts,
    matchesSearch,
    type StatusFilter,
} from "./lib/groups";

export type Tab = "activity" | "chat" | "details" | "findings";

/** The queue of checks with their runs, and what the sidebar shows of them. */
export function useChecksState(
    saved: SavedReview[],
    warn: (text: string) => void,
    journalEntries: number
) {
    const [drafts, setDrafts] = useState(() => restoreDrafts(saved));
    const [search, setSearch] = useState("");
    const [filter, setFilter] = useState<StatusFilter>("all");
    const [selection, setSelection] = useState("");
    const [chosenTab, setTab] = useState<Tab>();
    const [saving, setSaving] = useState(false);
    const [queue] = useState(() => new ReviewQueue(saved, warn, journalEntries));
    // The queue publishes a new map of runs with every change.
    const runs = useSyncExternalStore(queue.subscribe, queue.getSnapshot);
    const groups = groupDrafts(drafts, search, runs, filter);
    const counts = filterCounts(drafts, search, runs);
    const visible = groups.flatMap((group) => group.items);
    const draft =
        (visible.length ? visible : drafts).find((item) => draftKey(item) === selection) ??
        visible[0];
    const selected = draft ? draftKey(draft) : "";
    const run = runs.get(selected);
    const complete = Boolean(run?.report);
    const [wasComplete, setWasComplete] = useState(complete);
    const tab = chosenTab ?? (complete ? "findings" : "activity");

    // A different check or a newly completed report opens on its default tab.
    if (selected !== selection || wasComplete !== complete) {
        setWasComplete(complete);
        select(selected);
    }

    function select(key: string) {
        setSelection(key);
        setTab(undefined);
    }

    function reveal(item: Draft) {
        const key = draftKey(item);
        const run = queue.runs.get(key);
        if (!matchesSearch(search, item, run)) {
            setSearch("");
        }
        if (filter !== "all" && filterOf(run) !== filter) {
            setFilter("all");
        }
        select(key);
        requestAnimationFrame(() =>
            document.querySelector(".queue-row[aria-current]")?.scrollIntoView({ block: "nearest" })
        );
    }

    useEffect(() => queue.connect(), [queue]);

    const restore = useCallback(
        (reviews: SavedReview[]) => {
            queue.restoreReports(reviews);
            setDrafts(restoreDrafts(reviews));
        },
        [queue]
    );

    // Reject stale writes and never replace local checks while a job is running.
    const writing = useRef(false);

    async function save(next: Draft[]) {
        if (writing.current) {
            throw new Error("Wait for the current change to finish.");
        }
        writing.current = true;
        setSaving(true);
        try {
            if (!(await StorageService.ReplaceDrafts(drafts, next))) {
                if (queue.hasActiveJobs()) {
                    throw new Error(
                        "Your checks changed in another Obvizard window. Let the running checks finish, then reopen this window."
                    );
                }
                restore((await StorageService.Load()).reviews ?? []);
                throw new Error("Your checks were updated in another Obvizard window. Try again.");
            }
            queue.forgetMissing(next);
            setDrafts(next);
        } finally {
            writing.current = false;
            setSaving(false);
        }
    }

    useEffect(() => {
        let current = true;
        const idle = () =>
            !saving &&
            !writing.current &&
            !queue.hasActiveJobs() &&
            !document.querySelector("dialog[open]");
        function reload() {
            if (!idle()) {
                return;
            }
            void StorageService.Load()
                .then((state) => {
                    if (current && idle()) {
                        restore(state.reviews ?? []);
                    }
                })
                .catch(() => undefined);
        }
        window.addEventListener("focus", reload);
        return () => {
            current = false;
            window.removeEventListener("focus", reload);
        };
    }, [drafts, queue, runs, saving, restore]);

    return {
        queue,
        runs,
        drafts,
        draft,
        run,
        selected,
        select,
        reveal,
        tab,
        setTab,
        search,
        setSearch,
        filter,
        setFilter,
        counts,
        groups,
        visible,
        save,
        saving,
    };
}
