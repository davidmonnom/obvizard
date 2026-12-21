import {
    type CSSProperties,
    type FocusEvent,
    Fragment,
    type KeyboardEvent,
    useEffect,
    useId,
    useLayoutEffect,
    useRef,
    useState,
} from "react";
import { Browser } from "@wailsio/runtime";
import type { Link } from "../../bindings/obvizard/internal/addons";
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
import { usePullLinks } from "../lib/use_pull_links";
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

/**
 * A menu opened from a button in the toolbar: it takes the focus when it opens, closes on Escape,
 * on a click outside or when the focus leaves it, and the arrow keys move between its items.
 */
function useMenu() {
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

    function onBlur(event: FocusEvent) {
        if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget as Node)) {
            setOpen(false);
        }
    }

    return { open, setOpen, wrapper, toggle, id, close, onKeyDown, onBlur };
}

const openLink = (link: Link) => void Browser.OpenURL(link.url);

/**
 * Pages about the pull requests outside GitHub, from an addon, such as their builds and their
 * task: after the pull requests, each opening in the browser. `measure` draws them out of reach,
 * to learn their width.
 */
function InlineLinks({ links, measure = false }: { links: Link[]; measure?: boolean }) {
    return (
        <span className={measure ? "pull-links pull-links-whole" : "pull-links"}>
            {links.map((link) =>
                measure ? (
                    <span key={link.url} className="pr-chip pull-link">
                        <span className="pull-link-label">{link.label}</span>
                        <Icon name="external" size={12} />
                    </span>
                ) : (
                    <a
                        key={link.url}
                        className="pr-chip pull-link"
                        href={link.url}
                        title={`Open ${link.label}: ${link.url}`}
                        onClick={(event) => {
                            event.preventDefault();
                            openLink(link);
                        }}
                    >
                        <span className="pull-link-label">{link.label}</span>
                        <Icon name="external" size={12} />
                    </a>
                )
            )}
        </span>
    );
}

/** What the "Links" button shows, in the toolbar and in the probe that measures it. */
function LinksToggle() {
    return (
        <>
            <span className="pull-link-label">Links</span>
            <Icon name="chevronDown" size={12} />
        </>
    );
}

/**
 * The same links in a "Links" menu, when they don't fit after the main pull request: whole, so two
 * tasks are never both just "Task".
 */
function LinksMenu({ links }: { links: Link[] }) {
    const { open, setOpen, wrapper, toggle, id, close, onKeyDown, onBlur } = useMenu();
    return (
        <div
            className="menu pull-links pull-links-menu"
            ref={wrapper}
            onKeyDown={onKeyDown}
            onBlur={onBlur}
        >
            <button
                ref={toggle}
                className="pr-chip pull-link"
                aria-haspopup="menu"
                aria-expanded={open}
                aria-controls={id}
                onClick={() => setOpen(!open)}
            >
                <LinksToggle />
            </button>
            {open && (
                <div className="linked-list" id={id} role="menu" aria-label="Links">
                    {links.map((link) => (
                        <a
                            key={link.url}
                            className="linked-row"
                            role="menuitem"
                            href={link.url}
                            title={link.url}
                            onClick={(event) => {
                                event.preventDefault();
                                openLink(link);
                                close();
                            }}
                        >
                            <span className="linked-line">
                                <span>{link.label}</span>
                                <Icon name="external" size={12} className="linked-arrow" />
                            </span>
                        </a>
                    ))}
                </div>
            )}
        </div>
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
    const { open, setOpen, wrapper, toggle, id, close, onKeyDown, onBlur } = useMenu();

    return (
        <div className="menu linked-menu" ref={wrapper} onKeyDown={onKeyDown} onBlur={onBlur}>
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
 * The pull requests of a check, in the toolbar: a link for each one that fits, then a "+N" button
 * that lists them all when some don't, then the links to builds and tasks, folded into a menu when
 * they don't fit after the main pull request. All is measured on the links at full size.
 */
export function LinkedPulls({ draft, run }: { draft: Draft; run: ReviewRun | undefined }) {
    const urls = draftUrls(draft);
    const name = shortNames(urls);
    const links = usePullLinks(draft, run);
    const box = useRef<HTMLDivElement>(null);
    const probe = useRef<HTMLDivElement>(null);
    const [fitting, setFitting] = useState(urls.length);
    const [folded, setFolded] = useState(false);
    const measured = urls.length > 1 || links.length > 0;
    // The links' labels, not their count: a new task number can be wider than the one before.
    const labels = links.map((link) => link.label).join("\n");

    useLayoutEffect(() => {
        if (!measured) {
            return;
        }
        const measure = () => {
            if (!box.current || !probe.current) {
                return;
            }
            const gap = parseFloat(getComputedStyle(probe.current).columnGap) || 0;
            const chips = probe.current.querySelectorAll<HTMLElement>("a.pr-chip");
            const more = probe.current.querySelector<HTMLElement>(".pr-chip-more");
            const inline = probe.current.querySelector<HTMLElement>(".pull-links-whole");
            const menu = probe.current.querySelector<HTMLElement>(".pull-links-folded");
            // The builds and tasks stay inline while they fit after the main pull request and, with
            // others, its "+N"; the pull requests then share what is left.
            let fold = false;
            let extras = 0;
            if (inline && menu) {
                const main = chips[0]!;
                const least =
                    main.offsetLeft +
                    main.offsetWidth +
                    (chips.length > 1 && more ? gap + more.offsetWidth : 0);
                fold = least + gap + inline.offsetWidth > box.current.clientWidth;
                extras = gap + (fold ? menu : inline).offsetWidth;
            }
            const available = box.current.clientWidth - extras;
            setFolded(fold);
            // The main pull request always shows; each next one only if "+N" still fits after it.
            let count = 1;
            for (let shown = chips.length; shown > 1; shown--) {
                const last = chips[shown - 1]!;
                const rest = shown < chips.length && more ? gap + more.offsetWidth : 0;
                if (last.offsetLeft + last.offsetWidth + rest <= available) {
                    count = shown;
                    break;
                }
            }
            setFitting(count);
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(box.current!);
        observer.observe(probe.current!);
        return () => observer.disconnect();
    }, [measured, urls.length, draft.primary, draft.companion, labels]);

    const shown = urls.slice(0, Math.max(1, Math.min(fitting, urls.length)));
    const hidden = urls.length - shown.length;
    return (
        <div className="linked-pulls" ref={box}>
            {shown.map((url, index) => (
                <Fragment key={url}>
                    {index > 0 && (
                        <span className="linked-plus" aria-hidden="true">
                            +
                        </span>
                    )}
                    <PullChip url={url} name={name(url)} />
                </Fragment>
            ))}
            {hidden > 0 && <LinkedMenu draft={draft} run={run} hidden={hidden} />}
            {links.length > 0 &&
                (folded ? <LinksMenu links={links} /> : <InlineLinks links={links} />)}
            {/* Every link at full size, a "+N" and the links folded or not, out of sight: they
                decide what fits. */}
            {measured && (
                <div className="linked-probe" ref={probe} aria-hidden="true" inert>
                    {urls.map((url, index) => (
                        <Fragment key={url}>
                            {index > 0 && <span className="linked-plus">+</span>}
                            <PullChip url={url} name={name(url)} measure />
                        </Fragment>
                    ))}
                    <span className="pr-chip pr-chip-more">
                        +{urls.length - 1}
                        <Icon name="chevronDown" size={12} />
                    </span>
                    {links.length > 0 && (
                        <>
                            <InlineLinks links={links} measure />
                            <span className="pull-links pull-links-folded">
                                <span className="pr-chip pull-link">
                                    <LinksToggle />
                                </span>
                            </span>
                        </>
                    )}
                </div>
            )}
        </div>
    );
}
