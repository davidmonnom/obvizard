import {
    type CSSProperties,
    type KeyboardEvent,
    useEffect,
    useId,
    useLayoutEffect,
    useRef,
    useState,
} from "react";
import { useShellActions } from "../app";
import { maxPulls, type Draft } from "../lib/drafts";
import {
    draftUrls,
    openGitHub,
    prParts,
    repositoryOf,
    repositoryTitle,
    sourceFor,
} from "../lib/pulls";
import type { ReviewRun } from "../lib/reviews";
import { Icon } from "../ui/icon";

/** "enterprise" when every pull request comes from the same organisation, "odoo/enterprise" otherwise. */
function shortNames(urls: string[]): (url: string) => string {
    const owners = new Set(urls.map((url) => prParts(url).owner));
    return owners.size === 1 ? (url) => prParts(url).repository : repositoryOf;
}

/** One pull request: a link to it on GitHub. Only the repository name gives way, never the number. */
function PullChip({ url, name, measure }: { url: string; name: string; measure?: boolean }) {
    const number = prParts(url).number;
    return (
        <a
            className="pr-chip"
            href={url}
            title={`Open ${repositoryOf(url)} #${number} on GitHub`}
            tabIndex={measure ? -1 : undefined}
            style={{ "--digits": number.length + 1 } as CSSProperties}
            onClick={(event) => {
                event.preventDefault();
                openGitHub(url);
            }}
        >
            <span className="pr-chip-repo">{name}</span>
            <span className="pr-chip-number">#{number}</span>
            <Icon name="external" size={12} />
        </a>
    );
}

/** The menu that lists every pull request of the check, opened from the "+N" chip. */
function LinkedMenu({
    draft,
    run,
    hidden,
}: {
    draft: Draft;
    run: ReviewRun | undefined;
    hidden: number;
}) {
    const { compose } = useShellActions();
    const urls = draftUrls(draft);
    const [open, setOpen] = useState(false);
    const wrapper = useRef<HTMLDivElement>(null);
    const toggle = useRef<HTMLButtonElement>(null);
    const id = useId();

    useEffect(() => {
        if (!open) {
            return;
        }
        wrapper.current?.querySelector<HTMLElement>("[role=menuitem]")?.focus();
        function onOutside(event: PointerEvent) {
            if (!event.composedPath().includes(wrapper.current!)) {
                setOpen(false);
            }
        }
        document.addEventListener("pointerdown", onOutside, true);
        return () => document.removeEventListener("pointerdown", onOutside, true);
    }, [open]);

    function close() {
        setOpen(false);
        toggle.current?.focus();
    }

    function onKeyDown(event: KeyboardEvent) {
        if (!open) {
            return;
        }
        if (event.key === "Escape") {
            event.preventDefault();
            close();
            return;
        }
        const step = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
        if (step) {
            event.preventDefault();
            const items = Array.from(
                wrapper.current!.querySelectorAll<HTMLElement>("[role=menuitem]")
            );
            const index = items.indexOf(document.activeElement as HTMLElement);
            items[(index + step + items.length) % items.length]?.focus();
        }
    }

    return (
        <div
            className="menu linked-menu"
            ref={wrapper}
            onKeyDown={onKeyDown}
            onBlur={(event) => {
                if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) {
                    setOpen(false);
                }
            }}
        >
            <button
                ref={toggle}
                className="pr-chip pr-chip-more"
                aria-haspopup="menu"
                aria-expanded={open}
                aria-controls={id}
                aria-label={`${hidden} more linked pull request${hidden === 1 ? "" : "s"}`}
                onClick={() => setOpen(!open)}
            >
                +{hidden}
                <Icon name="chevronDown" size={12} />
            </button>
            {open && (
                <div className="linked-list" id={id} role="menu" aria-labelledby={id + "-title"}>
                    <div className="linked-head">
                        <span id={id + "-title"}>Linked pull requests</span>
                        <span className="linked-count">{urls.length}</span>
                    </div>
                    {urls.map((url, index) => {
                        const raw = sourceFor(run, url)?.title;
                        return (
                            <a
                                key={url}
                                className="linked-row"
                                role="menuitem"
                                href={url}
                                title={`Open ${repositoryOf(url)} #${prParts(url).number} on GitHub`}
                                onClick={(event) => {
                                    event.preventDefault();
                                    openGitHub(url);
                                    close();
                                }}
                            >
                                <span className="linked-line">
                                    <code className="linked-repo">{repositoryOf(url)}</code>
                                    <span className="pr-chip-number">#{prParts(url).number}</span>
                                    {index === 0 && <span className="linked-main">Main PR</span>}
                                    <Icon name="external" size={12} className="linked-arrow" />
                                </span>
                                {/* Shown once a check has read it from GitHub; never made up. */}
                                {raw && (
                                    <span className="linked-title">
                                        {repositoryTitle(repositoryOf(url), raw)}
                                    </span>
                                )}
                            </a>
                        );
                    })}
                    {urls.length < maxPulls && (
                        <div className="linked-foot">
                            <button
                                role="menuitem"
                                onClick={() => {
                                    setOpen(false);
                                    compose(draft.primary);
                                }}
                            >
                                Link another pull request…
                            </button>
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}

/**
 * The pull requests of a check, in the toolbar: one link, or a link for each when two fit,
 * otherwise the main one and a "+N" button that lists them all. Whether two fit is measured.
 */
export function LinkedPulls({ draft, run }: { draft: Draft; run: ReviewRun | undefined }) {
    const urls = draftUrls(draft);
    const name = shortNames(urls);
    const box = useRef<HTMLDivElement>(null);
    const probe = useRef<HTMLDivElement>(null);
    const [fits, setFits] = useState(true);

    useLayoutEffect(() => {
        if (urls.length !== 2) {
            return;
        }
        const measure = () => {
            if (box.current && probe.current) {
                setFits(probe.current.scrollWidth <= box.current.clientWidth);
            }
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(box.current!);
        observer.observe(probe.current!);
        return () => observer.disconnect();
    }, [urls.length, draft.primary, draft.companion]);

    const both = urls.length === 2 && fits;
    return (
        <div className="linked-pulls" ref={box}>
            {urls.length === 1 ? (
                <PullChip url={urls[0]!} name={name(urls[0]!)} />
            ) : both ? (
                <>
                    <PullChip url={urls[0]!} name={name(urls[0]!)} />
                    <span className="linked-plus" aria-hidden="true">
                        +
                    </span>
                    <PullChip url={urls[1]!} name={name(urls[1]!)} />
                </>
            ) : (
                <>
                    <PullChip url={urls[0]!} name={name(urls[0]!)} />
                    <LinkedMenu draft={draft} run={run} hidden={urls.length - 1} />
                </>
            )}
            {/* The two chips at full size, out of sight: they decide whether both fit. */}
            {urls.length === 2 && (
                <div className="linked-probe" ref={probe} aria-hidden="true" inert>
                    <PullChip url={urls[0]!} name={name(urls[0]!)} measure />
                    <span className="linked-plus">+</span>
                    <PullChip url={urls[1]!} name={name(urls[1]!)} measure />
                </div>
            )}
        </div>
    );
}
