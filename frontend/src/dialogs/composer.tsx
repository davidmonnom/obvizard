import { useRef, useState, type SubmitEvent } from "react";
import { useChecks, useFeedback, useShellActions } from "../app";
import { addDraft, draftKey, makeDraft, maxPulls, normalizePR, relatedUrls } from "../lib/drafts";
import { draftUrls } from "../lib/pulls";
import { isActive } from "../lib/reviews";
import { Icon } from "../ui/icon";
import { errorMessage } from "../lib/errors";
import { Dialog } from "./dialog";

/** One field for a related pull request: its id keeps React from mixing up fields when one is removed. */
interface RelatedField {
    id: number;
    /** A link already in the check being extended: shown, not editable. */
    kept?: string;
}

export function Composer({ primary }: { primary: string }) {
    const checks = useChecks();
    const feedback = useFeedback();
    const { setComposer, setSettings, confirm, start } = useShellActions();
    const { drafts, queue, saving } = checks;
    const linking = Boolean(primary);
    // Adding to a check that already reads several pull requests keeps them, then asks for one more.
    const extended = linking ? drafts.find((item) => item.primary === primary) : undefined;
    const [fields, setFields] = useState<RelatedField[]>(() => [
        ...(extended ? relatedUrls(extended) : []).map((kept, id) => ({ id, kept })),
        ...(linking ? [{ id: maxPulls }] : []),
    ]);
    const nextId = useRef(maxPulls + 1);
    const [error, setError] = useState("");
    const canAdd = fields.length + 1 < maxPulls;
    const cancel = () => {
        if (!saving) {
            setComposer(undefined);
        }
    };

    function addField() {
        const id = nextId.current++;
        setFields([...fields, { id }]);
        requestAnimationFrame(() => document.getElementById(`related-${id}`)?.focus());
    }

    function removeField(id: number) {
        const index = fields.findIndex((field) => field.id === id);
        const rest = fields.filter((field) => field.id !== id);
        setFields(rest);
        // Focus goes to the field that took its place, or to the button that adds one.
        const next = rest[index] ?? rest[index - 1];
        requestAnimationFrame(() =>
            document.getElementById(next ? `related-${next.id}` : "add-related")?.focus()
        );
    }

    async function onSubmit(event: SubmitEvent<HTMLFormElement>) {
        event.preventDefault();
        if (saving) {
            return;
        }
        const values = new FormData(event.currentTarget);
        const url = normalizePR(String(values.get("primary")).trim());
        const related = fields.map((field) =>
            normalizePR(field.kept ?? String(values.get(`related-${field.id}`) ?? "").trim())
        );
        const missing = related.findIndex((link) => !link);
        if (!url || missing >= 0) {
            setError("Paste the full link, like https://github.com/owner/repository/pull/123.");
            document.getElementById(url ? `related-${fields[missing]!.id}` : "pr-url")?.focus();
            return;
        }
        const links = related as string[];
        const existing = drafts.find((item) => {
            const urls = draftUrls(item);
            return [url, ...links].every((link) => urls.includes(link));
        });
        try {
            if (!linking && existing) {
                cancel();
                setSettings(false);
                checks.reveal(existing);
                feedback.notify({
                    text:
                        existing.companion && !links.length
                            ? "This pull request is already in Obvizard, checked together with related pull requests."
                            : "This pull request is already in Obvizard.",
                });
                return;
            }
            const next = addDraft(drafts, url, links);
            const replaced = drafts
                .filter((item) => !next.includes(item))
                .map((item) => queue.runs.get(draftKey(item)));
            if (replaced.some(isActive)) {
                throw new Error(
                    "One of these pull requests is being checked right now. Wait for it to finish, or stop it first."
                );
            }
            if (
                replaced.some((run) => run?.report) &&
                !(await confirm(
                    "Combine these checks?",
                    "Obvizard will check them together and delete their separate reports.",
                    "Combine"
                ))
            ) {
                return;
            }
            await checks.save(next);
            const key = draftKey(makeDraft(url, links));
            const added = next.find((item) => draftKey(item) === key)!;
            setComposer(undefined);
            setSettings(false);
            checks.reveal(added);
            feedback.warn("");
            if (!linking) {
                start(added);
            }
        } catch (error) {
            setError(errorMessage(error, "Obvizard couldn't add this check."));
        }
    }

    return (
        <Dialog id="composer" title="composer-title" cancel={cancel}>
            <form id="pr-form" noValidate onSubmit={onSubmit}>
                <header className="dialog-header">
                    <div>
                        <h2 id="composer-title">
                            {linking ? "Add a related pull request" : "Check a pull request"}
                        </h2>
                        <p id="composer-description">
                            {linking
                                ? "Obvizard checks them together, so it can follow the code from one repository to another."
                                : "Paste a GitHub link, then confirm what to share."}
                        </p>
                    </div>
                    <button
                        id="close-composer"
                        className="icon-button"
                        type="button"
                        aria-label="Close"
                        onClick={cancel}
                    >
                        <Icon name="close" />
                    </button>
                </header>
                <div className="field">
                    <label htmlFor="pr-url">Pull request link</label>
                    <input
                        id="pr-url"
                        name="primary"
                        type="url"
                        required
                        spellCheck={false}
                        defaultValue={primary}
                        readOnly={linking}
                        data-focus={!linking || undefined}
                        placeholder="https://github.com/owner/repository/pull/…"
                    />
                </div>
                {fields.length > 0 && (
                    <fieldset className="related-fields" id="related-fields">
                        <legend>Related pull requests</legend>
                        {fields.map((field, index) => (
                            <div className="related-row" key={field.id}>
                                <input
                                    id={`related-${field.id}`}
                                    name={`related-${field.id}`}
                                    type="url"
                                    required
                                    spellCheck={false}
                                    aria-label={`Related pull request link ${index + 1}`}
                                    defaultValue={field.kept}
                                    readOnly={Boolean(field.kept)}
                                    data-focus={
                                        (!field.kept &&
                                            index === fields.findIndex((item) => !item.kept)) ||
                                        undefined
                                    }
                                    placeholder="https://github.com/owner/repository/pull/…"
                                />
                                {!field.kept && (
                                    <button
                                        type="button"
                                        className="icon-button"
                                        aria-label={`Remove related pull request ${index + 1}`}
                                        title="Remove"
                                        onClick={() => removeField(field.id)}
                                    >
                                        <Icon name="close" />
                                    </button>
                                )}
                            </div>
                        ))}
                        <p className="field-hint">
                            Pull requests in other repositories that go with this one. Obvizard
                            checks them together, up to {maxPulls} in all.
                        </p>
                    </fieldset>
                )}
                {canAdd && (
                    <button
                        id="add-related"
                        className="text-button companion-toggle"
                        type="button"
                        aria-controls="related-fields"
                        onClick={addField}
                    >
                        {fields.length
                            ? "+ Add another related pull request"
                            : "+ Add a related pull request from another repository"}
                    </button>
                )}
                <p
                    id="composer-feedback"
                    className="field-status"
                    data-kind={error ? "error" : ""}
                    aria-live="polite"
                >
                    {error}
                </p>
                <footer className="dialog-actions">
                    <button
                        id="cancel-composer"
                        type="button"
                        className="button secondary"
                        onClick={cancel}
                    >
                        Cancel
                    </button>
                    <button
                        id="pr-submit"
                        type="submit"
                        className="button primary"
                        disabled={saving}
                    >
                        {linking ? "Add to this check" : "Continue"}
                    </button>
                </footer>
            </form>
        </Dialog>
    );
}
