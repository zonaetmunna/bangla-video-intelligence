/** A clear banner for SAMPLE (made-up) data, so nobody mistakes it for real results. */
export default function SampleNotice({ children }: { children?: React.ReactNode }) {
  return (
    <aside
      aria-label="Sample data notice"
      className="rounded-lg border border-warn-border bg-sample-bg px-4 py-3 text-sm text-sample-fg"
    >
      <strong className="font-semibold">SAMPLE data.</strong>{" "}
      {children ??
        "The lecture on this site is made up for the demo: a test video with no speech and hand-written Bangla text. It shows how the interface works. It is not real model output."}
    </aside>
  );
}
