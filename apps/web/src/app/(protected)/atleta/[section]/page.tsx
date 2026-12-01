import { notFound } from "next/navigation";
import { AthleteArea, isAthleteSection } from "@/features/athlete/athlete-area";
import { getAthlete } from "@/features/athlete/athlete-data";

export default async function AthleteSectionPage({ params }: { params: Promise<{ section: string }> }) {
  const { section } = await params;
  if (!isAthleteSection(section) || section === "inicio") notFound();
  return <AthleteArea section={section} athlete={await getAthlete()} />;
}
