import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Events, Updater } from "@wailsio/runtime";
import { UpdateProgress as UpdateProgressEvent } from "../../bindings/events";
import { UpdateService, UpdateStage } from "../../bindings/obvizard/internal/app";
import { useChecks, useFeedback, usePreferences, useShellActions } from "../app";

const checkInterval = 6 * 60 * 60 * 1000;
const packagedAppError = "Updates are available in the packaged desktop app.";
type ManualCheck = "idle" | "checking" | "current" | "failed";

// What the button says while an installed Linux package updates itself.
function packageProgress(stage: UpdateStage, percent: number): string {
    switch (stage) {
        case UpdateStage.UpdateDownloading:
            return percent > 0 ? `Downloading ${percent}%` : "Downloading…";
        case UpdateStage.UpdateVerifying:
            return "Verifying…";
        case UpdateStage.UpdateAuthorizing:
            return "Enter your password…";
        case UpdateStage.UpdateRestarting:
            return "Restarting…";
        default:
            return "";
    }
}

export function UpdateButton() {
    const feedback = useFeedback();
    const { confirm } = useShellActions();
    const checks = useChecks();
    const preferences = usePreferences();
    const [manualCheck, setManualCheck] = useState<ManualCheck>("idle");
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
            // An installed Linux package reports its own steps instead of Wails'.
            Events.On(UpdateProgressEvent, ({ data }) => {
                const text = data ? packageProgress(data.stage, data.percent) : "";
                if (text) {
                    setProgress(text);
                }
            }),
        ];
        return () => unsubscribe.forEach((off) => off());
    }, []);

    const version = check.isSuccess ? check.data : "";
    const installing = install.isPending || install.isSuccess;
    const showingStatus = manualCheck === "current" || manualCheck === "failed";

    useEffect(() => {
        if (!showingStatus) {
            return;
        }
        const timer = window.setTimeout(() => setManualCheck("idle"), 3000);
        return () => window.clearTimeout(timer);
    }, [showingStatus]);

    async function handleClick() {
        if (!version) {
            // Share an in-flight request, but keep automatic checks silent.
            setManualCheck("checking");
            const result = await check.refetch({ cancelRefetch: false });
            if (result.isError && result.error.message === packagedAppError) {
                setManualCheck("failed");
            } else if (result.isError) {
                setManualCheck("idle");
                feedback.notify({ text: result.error.message });
            } else {
                setManualCheck(result.isSuccess && !result.data ? "current" : "idle");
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

    if (showingStatus && !version && !installing) {
        return (
            <span className="brand-update" role="status" data-status={manualCheck}>
                {manualCheck === "failed" ? "Update failed" : "Up to date"}
            </span>
        );
    }

    const checking = manualCheck === "checking";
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
