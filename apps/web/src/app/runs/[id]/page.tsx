import { redirect } from "next/navigation";

/**
 * Every run this instance has ever produced was linked from a toast as
 * /runs/<id>, and Create has routed here since the beginning precisely because
 * the URL is shareable. That promise outlives the word "run".
 */
export default async function RunMoved({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  redirect(`/sessions/${id}`);
}
