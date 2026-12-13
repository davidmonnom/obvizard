import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Events, Updater } from "@wailsio/runtime";
import { UpdateService } from "../../bindings/obvizard/internal/app";
import { useApp } from "../app";

const checkInterval = 6 * 60 * 60 * 1000;

export function UpdateButton() {
    const { feedback, confirm, checks, preferences } = useApp();
    const [checking, setChecking] = useState(false);
    const [progress, setProgress] = useState("");
    const install = useMutation({
        mutationFn: (version: string) => UpdateService.InstallUpdate(version),
        onMutate: () => setProgress("Downloading…"),
        onError: (error) => feedback.notify({ text: error.message }),
    });
    const check = useQuery({
        queryKey: ["appUpdate"],
        queryFn: () => UpdateService.CheckForUpdates(),
        enabled: import.meta.env.PROD && !install.isPending && !install.isSuccess,
        refetchInterval: checkInterval,
        staleTime: checkInterval,
    });

    useEffect(() => {
        const events = Updater.Events;
        const unsubscribe = [
            Events.On(events.DownloadProgress, ({ data }) => {
                if (data.total > 0) {
                    const percent = Math.min(100, Math.round((100 * data.written) / data.total));
                    setProgress(`Downloading ${percent}%`);
                }
            }),
            Events.On(events.Verifying, () => setProgress("Verifying…")),
            Events.On(events.Installing, () => setProgress("Installing…")),
            Events.On(events.UpdateReady, () => setProgress("Restarting…")),
        ];
        return () => unsubscribe.forEach((off) => off());
    }, []);

    const version = check.isSuccess ? check.data : "";
    const installing = install.isPending || install.isSuccess;

    async function handleClick() {
        if (!version) {
            // Share a background request if one is running. Only explicit checks show a toast.
            setChecking(true);
            const result = await check.refetch({ cancelRefetch: false });
            setChecking(false);
            if (result.isError) {
                feedback.notify({ text: result.error.message });
            } else if (!result.data) {
                feedback.notify({ text: "Obvizard is up to date.", done: true });
            }
            return;
        }
        if (checks.queue.hasActiveJobs()) {
            feedback.notify({ text: "Finish or stop your checks before updating." });
            return;
        }
        const approved = await confirm(
            `Update to Obvizard ${version}?`,
            "Obvizard will download the update and restart.",
            "Update and restart",
            "primary"
        );
        if (approved) {
            install.mutate(version);
        }
    }

    const saving = checks.saving || preferences.save.isPending;
    const label = version ? "Update available" : "Check for update";
    return (
        <button
            type="button"
            className="brand-update"
            data-available={Boolean(version) && !installing}
            disabled={checking || installing || Boolean(version && (saving || check.isFetching))}
            title={version && !installing ? `Obvizard ${version} is available` : undefined}
            aria-live="polite"
            onClick={handleClick}
        >
            {installing ? progress : checking ? "Checking…" : label}
        </button>
    );
}
