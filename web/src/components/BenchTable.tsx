import type { BenchScore, BenchTable as Bench } from "@/lib/contracts";

function pct(v: number | null): string {
  return v === null ? "pending" : `${(v * 100).toFixed(1)}%`;
}

function Cell({ score }: { score: BenchScore | undefined }) {
  if (!score || (score.wer === null && score.cer === null)) {
    return <td className="px-3 py-2 text-center text-muted">pending</td>;
  }
  return (
    <td className="px-3 py-2 text-center tabular-nums">
      {pct(score.wer)} <span className="text-muted">/ {pct(score.cer)}</span>
    </td>
  );
}

/** ASR benchmark table (server component). Placeholder rows show "pending", never made-up numbers. */
export default function BenchTable({ bench }: { bench: Bench }) {
  return (
    <div className="flex flex-col gap-2">
      {bench.status === "placeholder" && (
        <p className="rounded-md border border-warn-border bg-warn-bg px-3 py-2 text-sm text-warn-fg">{bench.note}</p>
      )}
      <div className="overflow-x-auto rounded-lg border border-line">
        <table className="w-full min-w-[36rem] text-sm">
          <caption className="sr-only">ASR word error rate and character error rate per model and test set. Lower is better.</caption>
          <thead className="bg-surface-2">
            <tr>
              <th scope="col" className="px-3 py-2 text-left">
                Model
              </th>
              {bench.datasets.map((d) => (
                <th key={d.id} scope="col" className="px-3 py-2 text-center">
                  {d.label}
                  <span className="block text-xs font-normal text-muted">WER / CER</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {bench.rows.map((row) => (
              <tr key={row.model}>
                <th scope="row" className="px-3 py-2 text-left font-medium">
                  {row.model}
                  {row.note && <span className="block text-xs font-normal text-muted">{row.note}</span>}
                </th>
                {bench.datasets.map((d) => (
                  <Cell key={d.id} score={row.results[d.id]} />
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted">Lower is better. Text is normalised the same way for every model before scoring.</p>
    </div>
  );
}
