import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test, vi } from "vitest";
import { fr } from "@/lib/i18n/dictionaries/fr";
import type { ListedCorrection } from "@/lib/video/corrections";
import { ClaimCorrectionsPanel } from "./claim-corrections-panel";

const copy = fr.app.claimCorrection.panel;

const appliedCorrection: ListedCorrection = {
  claimKey: "key-1",
  claimText: "Le chômage a baissé",
  verdict: "credible",
  reason: "L'INSEE le confirme.",
  sourceUrl: "https://insee.fr/chomage",
  applied: true,
};
const orphanedCorrection: ListedCorrection = {
  ...appliedCorrection,
  claimKey: "key-2",
  claimText: "La dette double",
  sourceUrl: "",
  applied: false,
};

function renderPanel({
  corrections = [appliedCorrection],
  withdraw = async () => {},
}: Partial<Parameters<typeof ClaimCorrectionsPanel>[0]> = {}) {
  render(
    <ClaimCorrectionsPanel
      corrections={corrections}
      withdraw={withdraw}
    />,
  );
}

const clickWithdraw = () =>
  userEvent.click(screen.getByRole("button", { name: /Retirer/ }));

describe("ClaimCorrectionsPanel", () => {
  test("lists each correction and flags the one whose claim is gone", () => {
    renderPanel({ corrections: [appliedCorrection, orphanedCorrection] });

    const [applied, orphaned] = screen.getAllByRole("listitem");
    expect(applied).toHaveTextContent("Le chômage a baissé");
    expect(applied).toHaveTextContent("Fiable");
    expect(applied).toHaveTextContent("L'INSEE le confirme.");
    expect(within(applied).getByRole("link")).toHaveAttribute(
      "href",
      "https://insee.fr/chomage",
    );
    expect(applied).not.toHaveTextContent(copy.notApplied);
    expect(orphaned).toHaveTextContent(copy.notApplied);
    expect(within(orphaned).queryByRole("link")).not.toBeInTheDocument();
  });

  test("withdraws the correction of the button that was pressed", async () => {
    const withdraw = vi.fn(async () => {});
    renderPanel({ withdraw });
    await clickWithdraw();
    expect(withdraw).toHaveBeenCalledWith("key-1");
    expect(screen.getByRole("button", { name: /Retirer/ })).toBeEnabled();
  });

  test("says when a withdrawal failed", async () => {
    renderPanel({ withdraw: () => Promise.reject(new Error("offline")) });
    await clickWithdraw();
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.withdrawFailed);
  });
});
