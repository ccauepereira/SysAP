import { AthleteArea } from "@/features/athlete/athlete-area";
import { getAthlete } from "@/features/athlete/athlete-data";

export default async function AthletePage() {
  return <AthleteArea section="inicio" athlete={await getAthlete()} />;
}
