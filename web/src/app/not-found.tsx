import Link from "next/link";

export default function NotFound() {
  return (
    <section className="flex flex-col gap-3">
      <h1 className="text-2xl font-semibold">Page not found</h1>
      <p>
        <Link href="/" className="text-accent underline">
          Go to the home page
        </Link>
      </p>
    </section>
  );
}
