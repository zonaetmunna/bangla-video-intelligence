import type { Metadata } from "next";
import { notFound } from "next/navigation";
import SampleNotice from "@/components/SampleNotice";
import VideoApp from "@/components/VideoApp";
import { loadDemoIndex, loadDemoVideo } from "@/lib/server/demo-data";

// Static export: one page per demo video, nothing else.
export const dynamicParams = false;

export async function generateStaticParams(): Promise<{ id: string }[]> {
  const index = await loadDemoIndex();
  return index.videos.map((v) => ({ id: v.video_id }));
}

export async function generateMetadata({ params }: PageProps<"/video/[id]">): Promise<Metadata> {
  const { id } = await params;
  const bundle = await loadDemoVideo(id);
  return { title: bundle ? `${bundle.video.title} | Bangla Video Intelligence` : "Not found" };
}

export default async function VideoPage({ params }: PageProps<"/video/[id]">) {
  const { id } = await params;
  const bundle = await loadDemoVideo(id);
  if (!bundle) notFound();

  return (
    <>
      <h1 className="text-2xl font-semibold">{bundle.video.title}</h1>
      {/SAMPLE/.test(bundle.video.title) && <SampleNotice />}
      <VideoApp bundle={bundle} />
    </>
  );
}
