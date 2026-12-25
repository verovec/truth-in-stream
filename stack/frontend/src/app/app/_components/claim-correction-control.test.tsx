import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test, vi } from "vitest";
import type { CorrectClaim } from "@/hooks/use-claim-corrections";
import { fr } from "@/lib/i18n/dictionaries/fr";
import type { LiveClaim } from "@/lib/live/claims";
import { ClaimCorrectionControl } from "./claim-correction-control";

const copy = fr.app.claimCorrection;

const pipelineClaim: LiveClaim = {
  claimId: "c1",
  text: "Le chômage a baissé",
  status: "verified",
  source: "verified",
  verdict: "disputed",
  rationale: "Aucune source.",
  sourceUrl: "https://example.org/machine",
};

async function openForm(claim: LiveClaim, onCorrect: CorrectClaim) {
  render(<ClaimCorrectionControl claim={claim} onCorrect={onCorrect} />);
  await userEvent.click(screen.getByRole("button", { name: copy.open }));
}

const verdictField = () => screen.getByLabelText(copy.form.verdict);
const reasonField = () => screen.getByLabelText(copy.form.reason);
const sourceField = () => screen.getByLabelText(new RegExp(copy.form.source));
const save = () =>
  userEvent.click(screen.getByRole("button", { name: copy.form.save }));

async function fillCredibleCorrection() {
  await userEvent.selectOptions(verdictField(), "credible");
  await userEvent.type(reasonField(), "L'INSEE le confirme.");
  await userEvent.type(sourceField(), "https://insee.fr/chomage");
}

describe("ClaimCorrectionControl", () => {
  test("sends the admin's verdict, reason and source, then closes", async () => {
    const onCorrect = vi.fn<CorrectClaim>(async () => {});
    await openForm(pipelineClaim, onCorrect);
    await fillCredibleCorrection();
    await save();

    expect(onCorrect).toHaveBeenCalledWith({
      claimText: "Le chômage a baissé",
      verdict: "credible",
      reason: "L'INSEE le confirme.",
      sourceUrl: "https://insee.fr/chomage",
    });
    expect(screen.queryByRole("form")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: copy.open })).toHaveFocus();
  });

  test("leaves the focus where the admin went on typing during the save", async () => {
    let finishSave = () => {};
    const onCorrect = () => new Promise<void>((resolve) => (finishSave = resolve));
    render(<input aria-label="elsewhere" />);
    await openForm(pipelineClaim, onCorrect);
    await fillCredibleCorrection();
    await save();
    const elsewhere = screen.getByLabelText("elsewhere");
    await userEvent.click(elsewhere);
    finishSave();

    await waitFor(() => expect(screen.queryByRole("form")).not.toBeInTheDocument());
    expect(elsewhere).toHaveFocus();
  });

  test("the button says which claim it corrects", () => {
    render(<ClaimCorrectionControl claim={pipelineClaim} onCorrect={vi.fn()} />);
    expect(screen.getByRole("button", { name: copy.open })).toHaveAccessibleDescription(
      pipelineClaim.text,
    );
  });

  test("shows the whole claim, and bounds the reason to what is accepted", async () => {
    await openForm(pipelineClaim, vi.fn());
    expect(screen.getByText(pipelineClaim.text)).toBeInTheDocument();
    expect(reasonField()).toHaveAttribute("maxlength", "1000");
  });

  test("does not take spaces for a reason", async () => {
    const onCorrect = vi.fn<CorrectClaim>();
    await openForm(pipelineClaim, onCorrect);
    await fillCredibleCorrection();
    await userEvent.clear(reasonField());
    await userEvent.type(reasonField(), "   ");
    await save();

    expect(reasonField()).toBeInvalid();
    expect(onCorrect).not.toHaveBeenCalled();
  });

  test("proposes nothing in place of the admin's own decision", async () => {
    const onCorrect = vi.fn<CorrectClaim>();
    await openForm(pipelineClaim, onCorrect);
    expect(verdictField()).toHaveValue("");
    expect(reasonField()).toHaveValue("");
    expect(sourceField()).toHaveValue("");

    await save();
    expect(onCorrect).not.toHaveBeenCalled();
  });

  test("requires a web page as source, except for an unverifiable verdict", async () => {
    const onCorrect = vi.fn<CorrectClaim>(async () => {});
    await openForm(pipelineClaim, onCorrect);
    await fillCredibleCorrection();
    await userEvent.clear(sourceField());
    await save();
    await userEvent.type(sourceField(), "javascript:alert(1)");
    await save();
    expect(onCorrect).not.toHaveBeenCalled();

    await userEvent.clear(sourceField());
    await userEvent.selectOptions(verdictField(), "unverifiable");
    await save();
    expect(onCorrect).toHaveBeenCalledTimes(1);
  });

  test("starts from the earlier human decision when the claim is already corrected", async () => {
    await openForm({ ...pipelineClaim, source: "human" }, vi.fn());
    expect(verdictField()).toHaveValue("disputed");
    expect(reasonField()).toHaveValue("Aucune source.");
    expect(sourceField()).toHaveValue("https://example.org/machine");
  });

  test("keeps what was typed when saving fails", async () => {
    await openForm(pipelineClaim, async () => {
      throw new Error("offline");
    });
    await fillCredibleCorrection();
    await save();

    expect(await screen.findByRole("alert")).toHaveTextContent(copy.form.failed);
    expect(reasonField()).toHaveValue("L'INSEE le confirme.");
    expect(screen.getByRole("button", { name: copy.form.save })).toBeEnabled();
  });

  test("cannot be cancelled once it is being saved", async () => {
    await openForm(pipelineClaim, () => new Promise(() => {}));
    await fillCredibleCorrection();
    await save();
    expect(screen.getByRole("button", { name: copy.form.cancel })).toBeDisabled();
  });

  test("cancel closes the form without saving", async () => {
    const onCorrect = vi.fn<CorrectClaim>();
    await openForm(pipelineClaim, onCorrect);
    await userEvent.click(screen.getByRole("button", { name: copy.form.cancel }));
    expect(screen.queryByRole("form")).not.toBeInTheDocument();
    expect(onCorrect).not.toHaveBeenCalled();
  });
});
