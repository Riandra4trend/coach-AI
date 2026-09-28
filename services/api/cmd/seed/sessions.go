package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/football-coach-ai/api/internal/training"
)

// drill is one activity of a session template. Its weight is its share of the session, so one
// template scales to a 60-minute U10 session and a 90-minute U16 session alike.
type drill struct {
	title, objective, setup                  string
	weight                                   int
	rules, points, progressions, regressions []string
	kit                                      []training.Equipment
}

// sessionTemplate is a reusable session. Titles use the words the training-balance classifier
// recognises (in English and Indonesian), so the analytics page shows a spread of themes.
type sessionTemplate struct {
	key, title, titleID, objective, load, why string
	minAge, maxAge                            int
	drills                                    []drill
	metrics                                   []string
}

func (t sessionTemplate) suits(age int) bool {
	return age >= t.minAge && (t.maxAge == 0 || age <= t.maxAge)
}

func kit(pairs ...any) []training.Equipment {
	items := make([]training.Equipment, 0, len(pairs)/2)
	for index := 0; index+1 < len(pairs); index += 2 {
		items = append(items, training.Equipment{Name: pairs[index].(string), Quantity: pairs[index+1].(int)})
	}
	return items
}

func reflection(question string) drill {
	return drill{title: "Reflection", objective: "Confirm what the players noticed", setup: "Group circle at the end of the session",
		weight: 5, rules: []string{}, points: []string{question}, progressions: []string{}, regressions: []string{}, kit: kit()}
}

var sessionLibrary = []sessionTemplate{
	{
		key: "rondo", title: "Rondo circulation and passing rhythm", titleID: "Rondo dan operan cepat", minAge: 10, load: "MEDIUM",
		objective: "Keep the ball under pressure with quick passing and good support angles",
		why:       "Possession is the base of our game model; rondos give every player many passes and decisions under pressure.",
		drills: []drill{
			{"Passing pattern activation", "Raise intensity and passing quality", "Diamond of four cones 12 m apart, groups of five, two balls per group", 15,
				[]string{"Pass and follow your pass", "Receive on the back foot"}, []string{"Check away before checking to the ball", "Open the hips to see the next target", "Pass into the receiver's front foot"},
				[]string{"Add a second ball"}, []string{"Unlimited touches"}, kit("cone", 8, "football", 6)},
			{"Rondo 4v1 and 5v2", "Keep possession against pressure", "10x10 m squares for 4v1 and 15x15 m squares for 5v2", 35,
				[]string{"The defender who wins the ball swaps with the player who lost it", "Ten passes score a point"},
				[]string{"Give the ball carrier two passing options", "Play away from the pressure", "Scan before the ball arrives"},
				[]string{"Two-touch limit"}, []string{"Bigger square", "Defender at walking pace"}, kit("cone", 16, "bib", 6, "football", 6)},
			{"6v6 possession game with end targets", "Switch play and find the target player", "35x25 m area with a target player at each end", 35,
				[]string{"Score by playing into a target and receiving it back", "Targets have two touches"},
				[]string{"Form triangles around the ball", "Switch play when one side is crowded", "Move after every pass"},
				[]string{"Three-touch limit"}, []string{"Add a neutral player"}, kit("bib", 12, "cone", 10, "football", 8)},
			reflection("Ask two players when they chose to play away from pressure."),
		},
		metrics: []string{"Rondo groups reach ten passes at least three times in five minutes", "Fewer passes into a covered teammate"},
	},
	{
		key: "receiving", title: "Receiving under pressure and scanning", titleID: "Menerima bola di bawah tekanan", minAge: 10, load: "MEDIUM",
		objective: "Improve first touch and body orientation when receiving in midfield",
		why:       "Players lose the ball after receiving with a marker behind; scanning and an open body shape reduce those losses.",
		drills: []drill{
			{"Activation and passing rhythm", "Raise intensity and the quality of the first touch", "20x20 m grid, groups of four, two balls per group", 15,
				[]string{"Two touches maximum", "Receive across the body"}, []string{"Check the far shoulder before the ball arrives", "Open the hips to the next pass"},
				[]string{"One touch"}, []string{"Unlimited touches"}, kit("cone", 8, "football", 6)},
			{"Receiving with a marker behind", "Protect the ball and turn away from pressure", "12x12 m squares, 3v1 with a passive marker behind the receiver", 25,
				[]string{"The defender starts one metre behind the receiver"}, []string{"Feel the defender, then choose the turn", "First touch out of the pressure line"},
				[]string{"Active defender"}, []string{"Defender walks"}, kit("cone", 12, "bib", 6, "football", 4)},
			{"4v4 plus three positional game", "Find the free player under realistic pressure", "30x25 m area with three neutral players", 30,
				[]string{"Neutrals play with the team in possession", "Six passes score a point"}, []string{"Scan before receiving", "Support behind the pressing line"},
				[]string{"Neutrals limited to two touches"}, []string{"Add a fourth neutral"}, kit("bib", 12, "cone", 10, "football", 4)},
			{"Game with build-up zones", "Apply the session in a game picture", "Small-sided game on a 50x40 m pitch with a build-up zone at each end", 20,
				[]string{"A goal after playing through the zone counts double"}, []string{"Receive on the back foot", "Play forward when the picture allows"},
				[]string{"Man marking in the build-up zone"}, []string{"One free player in the zone"}, kit("mini goal", 2, "bib", 6, "football", 2)},
			reflection("Ask two players what they saw before receiving."),
		},
		metrics: []string{"Players scan before more than half of their receptions", "Fewer backward first touches under pressure"},
	},
	{
		key: "buildup", title: "Building from the back against a front three", titleID: "Membangun serangan dari belakang", minAge: 12, load: "MEDIUM",
		objective: "Play out from the goalkeeper through the first line of pressure",
		why:       "Our game model starts every attack from the goalkeeper; the team needs clear patterns against a high press.",
		drills: []drill{
			{"Goalkeeper and back line patterns", "Rehearse the first pass options from the goalkeeper", "Half pitch, goalkeeper and back line against three poles as a front three", 15,
				[]string{"Start every pattern from the goalkeeper", "Centre-backs split wide on the goal kick"},
				[]string{"Goalkeeper's first touch goes forward", "Full-backs high and wide to stretch the press", "Pass to the receiver's far foot"},
				[]string{"Replace the poles with passive defenders"}, []string{"Unopposed patterns"}, kit("pole", 6, "cone", 12, "football", 10)},
			{"6v3 build-up to three gates", "Beat the first pressing line with numbers", "Defensive third: goalkeeper and five players against three pressers, three 3 m cone gates on the halfway line", 30,
				[]string{"Attackers score by passing or dribbling through a gate", "Pressers score in the big goal after winning the ball"},
				[]string{"Create an extra player around the ball", "Midfielder shows between the pressers", "Recognise when to go long to the free gate"},
				[]string{"Add a fourth presser"}, []string{"Pressers start from the halfway line"}, kit("cone", 12, "bib", 8, "full-size goal", 1, "football", 10)},
			{"Build-up game with a goalkeeper bonus", "Choose between short and long build-up in a game", "Two-thirds of a pitch, equal teams with goalkeepers", 35,
				[]string{"A goal counts double if the build-up started with the goalkeeper", "Restart from the goalkeeper after every goal"},
				[]string{"Stay calm on the ball: the press is a cue to move it", "Third-man combination to break the first line"},
				[]string{"Man-marking press on the goalkeeper"}, []string{"Pressers may not enter the penalty area"}, kit("bib", 16, "cone", 16, "full-size goal", 2, "football", 12)},
			reflection("Ask the back line which trigger told them to go long."),
		},
		metrics: []string{"Build-up reaches the middle third in at least half of the goalkeeper restarts", "Fewer losses in our defensive third"},
	},
	{
		key: "positional", title: "Positional possession game 6v6 plus three", titleID: "Permainan posisi dan penguasaan bola", minAge: 12, load: "MEDIUM",
		objective: "Find the free player between the lines with good support angles",
		why:       "Midfield overloads are how we progress the ball; players need to recognise the free player quickly.",
		drills: []drill{
			{"Rondo 5v2 with a split pass", "Pass between the two defenders", "15x15 m square, five attackers and two defenders", 15,
				[]string{"A pass between the defenders scores two points"}, []string{"Move to open the passing lane", "Disguise the split pass"},
				[]string{"Two-touch limit"}, []string{"Bigger square"}, kit("cone", 8, "bib", 4, "football", 6)},
			{"6v6 plus three positional game", "Receive between the lines and play forward", "40x30 m area in three vertical channels, three neutral players", 35,
				[]string{"Neutrals play with the team in possession", "A pass through the middle channel between two opponents scores a point"},
				[]string{"Position between two opponents to receive", "Third player runs to receive the lay-off", "Width from the wide channels, depth from the forward"},
				[]string{"Neutrals limited to one touch"}, []string{"Add a fourth neutral"}, kit("bib", 15, "cone", 16, "football", 8)},
			{"Directional game through midfield", "Progress through the midfield zone before scoring", "50x40 m pitch with a 10 m midfield zone", 35,
				[]string{"Score by dribbling over the end line after passing through the midfield zone"},
				[]string{"Receive half-turned in the zone", "Play forward on the first touch when possible"},
				[]string{"Only one-touch passes in the zone"}, []string{"Remove the zone rule for the defending team"}, kit("bib", 16, "cone", 20, "football", 8)},
			reflection("Ask a midfielder how they knew they were free."),
		},
		metrics: []string{"More passes received between the lines than last week", "Midfielders receive half-turned more often"},
	},
	{
		key: "combination", title: "Combination play and third-man runs in the final third", titleID: "Kombinasi dan umpan terobosan di sepertiga akhir", minAge: 12, load: "MEDIUM",
		objective: "Create chances with wall passes, overlaps and runs in behind",
		why:       "We reach the final third but create few clear chances; combinations and third-man runs open compact defences.",
		drills: []drill{
			{"Wall pass and third-man run patterns", "Automate the timing of combinations", "Pattern in front of the penalty area with two poles as defenders and a goalkeeper", 20,
				[]string{"Finish every pattern with a shot", "Change the starting side every round"},
				[]string{"Pass into the front foot to set up the lay-off", "Run when the passer's head is up", "Weight the through ball into the runner's path"},
				[]string{"Add a recovering defender"}, []string{"Walk through the pattern first"}, kit("pole", 4, "full-size goal", 1, "football", 12)},
			{"3v2 attacks to goal", "Fix a defender and release at the right moment", "Attacking half: three attackers from the halfway line against two defenders and a goalkeeper", 30,
				[]string{"Attack within eight seconds", "Defenders counter to two mini goals if they win the ball"},
				[]string{"Carry the ball at a defender to fix them", "Release the pass when the defender commits", "Finish early when the gap opens"},
				[]string{"Add a recovering defender after three seconds"}, []string{"3v1"}, kit("mini goal", 2, "full-size goal", 1, "bib", 6, "cone", 8, "football", 12)},
			{"Game with a final-third bonus", "Use combinations in a game", "Two-thirds of a pitch, equal teams with goalkeepers", 35,
				[]string{"A goal after a wall pass or a third-man run counts double"},
				[]string{"Look for the runner before the defender turns", "Support the ball carrier at short distance in the final third"},
				[]string{"Limit touches in the final third"}, []string{"Add a neutral attacker"}, kit("bib", 16, "full-size goal", 2, "football", 10)},
			reflection("Ask the forwards when the run in behind was on."),
		},
		metrics: []string{"More shots from inside the penalty area", "At least three chances created through combinations in the game"},
	},
	{
		key: "wide", title: "Wide overloads and crossing", titleID: "Serangan dari sisi sayap dan umpan silang", minAge: 12, load: "MEDIUM",
		objective: "Create 2v1 situations on the wing and deliver crosses into the box",
		why:       "Opponents defend the centre; overloads on the wing and good delivery give our forwards chances.",
		drills: []drill{
			{"Crossing and finishing pattern", "Deliver early crosses and attack the box", "Full-size goal, crossers on both flanks and three attackers arriving in the box", 20,
				[]string{"Near post, far post and cut-back runs every time"}, []string{"Look up before crossing", "Attack the ball, do not wait for it", "Arrive late at the far post"},
				[]string{"Add two defenders"}, []string{"Crosses from a stationary ball"}, kit("full-size goal", 1, "cone", 10, "football", 14)},
			{"2v1 on the wing into the box", "Use the overlap or underlap to beat the full-back", "Wide channel 15 m wide: winger and full-back against one defender, two forwards against one centre-back in the box", 30,
				[]string{"Cross within ten seconds", "Defenders counter to a mini goal"}, []string{"Winger fixes the defender inside", "Full-back times the overlap", "Cross or cut back depending on the defender's position"},
				[]string{"2v2 on the wing"}, []string{"Passive defender"}, kit("full-size goal", 1, "mini goal", 1, "bib", 6, "cone", 12, "football", 12)},
			{"Game with free wide channels", "Use width in a game", "Two-thirds of a pitch with 10 m wide channels on each side", 35,
				[]string{"Only one attacker may enter a channel at a time, no defenders", "A goal from a cross counts double"},
				[]string{"Switch play to the free side quickly", "Fill the box with three players when the ball is wide"},
				[]string{"One defender may enter the channel"}, []string{"Two attackers may enter the channel"}, kit("bib", 16, "cone", 16, "full-size goal", 2, "football", 10)},
			reflection("Ask the wide players when they chose to cross or cut back."),
		},
		metrics: []string{"More crosses reaching a teammate", "More overlaps completed in the game"},
	},
	{
		key: "finishing", title: "Finishing in and around the box", titleID: "Penyelesaian akhir di depan gawang", minAge: 8, load: "MEDIUM",
		objective: "Finish with composure from different angles, first time and after a touch",
		why:       "The team creates chances but converts few; repetition of realistic finishes builds composure.",
		drills: []drill{
			{"Shooting gates warm-up", "Strike the ball cleanly with both feet", "Pairs passing through cone gates, then a strike on goal from 12 m", 15,
				[]string{"Alternate feet every repetition"}, []string{"Plant foot beside the ball", "Lock the ankle and strike through the middle of the ball"},
				[]string{"First-time finish"}, []string{"Closer to goal"}, kit("cone", 12, "full-size goal", 1, "football", 12)},
			{"Turn and finish", "Receive with the back to goal, turn and shoot", "Edge of the box: a server, a receiver and a passive defender", 30,
				[]string{"Two touches to turn and shoot"}, []string{"Check the defender's position before receiving", "Turn away from pressure", "Shoot across the goalkeeper"},
				[]string{"Active defender"}, []string{"No defender"}, kit("full-size goal", 1, "cone", 6, "bib", 4, "football", 12)},
			{"Small-sided game: shoot on sight", "Take chances quickly in a game", "30x25 m area with two full-size goals and goalkeepers", 35,
				[]string{"Shots allowed from anywhere", "A first-time goal counts double"}, []string{"Shoot when you see the target", "Follow every shot for rebounds"},
				[]string{"Two-touch limit"}, []string{"Bigger goals"}, kit("full-size goal", 2, "bib", 10, "football", 10)},
			reflection("Ask players which finish they want to practise at home."),
		},
		metrics: []string{"More shots on target than off target in the game", "Players follow shots for rebounds"},
	},
	{
		key: "dribbling", title: "1v1 dribbling: beat a defender", titleID: "Menggiring bola dan 1 lawan 1", minAge: 8, maxAge: 14, load: "MEDIUM",
		objective: "Beat a defender with a change of direction and a burst of speed",
		why:       "Confident 1v1 players unbalance any defence; young players need many attempts in a safe environment.",
		drills: []drill{
			{"Ball mastery in the square", "Warm up with many touches", "15x15 m square, one ball per player", 15,
				[]string{"Change move on the coach's call"}, []string{"Keep the ball close", "Use both feet and all surfaces", "Head up between touches"},
				[]string{"Add a defender who tags"}, []string{"Slower tempo"}, kit("cone", 8, "football", 16)},
			{"1v1 to two gates", "Beat the defender and dribble through a gate", "10x15 m channels with two 2 m gates at the end", 30,
				[]string{"The defender counters to the start line if they win the ball"}, []string{"Attack the defender's front foot", "Change of pace after the move", "Protect the ball with the body"},
				[]string{"Defender starts closer"}, []string{"Wider gates"}, kit("cone", 24, "bib", 8, "football", 10)},
			{"3v3 to four mini goals", "Use 1v1 skills in a game", "25x20 m area with a mini goal in each corner", 35,
				[]string{"A goal after beating an opponent counts double"}, []string{"Take players on in the attacking half", "Look for the free mini goal"},
				[]string{"Only goals after a 1v1 win count"}, []string{"Add a neutral player"}, kit("mini goal", 4, "bib", 6, "cone", 8, "football", 8)},
			reflection("Ask which move worked best against a fast defender."),
		},
		metrics: []string{"Every player attempts at least ten 1v1s", "More successful take-ons in the game"},
	},
	{
		key: "defending1v1", title: "1v1 defending: delay, jockey and win the ball", titleID: "Bertahan satu lawan satu", minAge: 10, maxAge: 14, load: "MEDIUM",
		objective: "Delay the attacker, show them away from goal and tackle at the right moment",
		why:       "Defenders dive in too early; patience and body shape win more duels.",
		drills: []drill{
			{"Shadow defending", "Rehearse body shape and footwork", "Pairs in 10 m channels, the attacker walks with the ball", 15,
				[]string{"Defender mirrors without tackling"}, []string{"Low centre of gravity, side-on", "Arm's length distance", "Show the attacker onto the weaker foot"},
				[]string{"Attacker jogs"}, []string{"Attacker without a ball"}, kit("cone", 16, "football", 10)},
			{"1v1 channels to an end line", "Stop the attacker crossing the line", "10x20 m channels, attacker scores by stopping the ball on the end line", 30,
				[]string{"Defender scores by winning the ball and passing to the coach"}, []string{"Close down quickly, then slow down", "Tackle when the ball is away from the attacker's foot"},
				[]string{"Narrower channel"}, []string{"Wider channel for the defender"}, kit("cone", 20, "bib", 8, "football", 10)},
			{"2v2 plus goalkeepers", "Pressure, cover and balance in pairs", "25x20 m area with two goals and goalkeepers", 35,
				[]string{"Rotate pairs every two minutes"}, []string{"First defender presses, second covers at an angle", "Communicate who presses"},
				[]string{"3v3"}, []string{"2v1 for the defenders"}, kit("full-size goal", 2, "bib", 8, "cone", 8, "football", 8)},
			reflection("Ask defenders when they decided to tackle."),
		},
		metrics: []string{"Fewer fouls from diving in", "More duels won in the 2v2 game"},
	},
	{
		key: "pressing", title: "Compact mid-block and pressing triggers", titleID: "Blok tengah kompak dan pemicu pressing", minAge: 12, load: "HIGH",
		objective: "Press together on clear triggers and keep short distances in the block",
		why:       "We concede when the block stretches; pressing on shared triggers keeps the team compact.",
		drills: []drill{
			{"Shadow shape with pressing triggers", "Move as a unit on the coach's trigger", "Half pitch, full team shape against a coach moving the ball between servers", 15,
				[]string{"Press on a back pass, a poor touch or a pass to the touchline"}, []string{"Nearest player presses, the rest shift and cover", "Distances between lines no more than 10-15 m"},
				[]string{"Servers play at match speed"}, []string{"Walk-through"}, kit("cone", 16, "football", 6)},
			{"6v4 pressing in the middle third", "Win the ball back in the middle third", "Middle third: six attackers try to keep the ball, four pressers win it and counter to two mini goals", 30,
				[]string{"Pressers score by winning the ball and scoring within six seconds"}, []string{"Press the ball carrier from the inside out", "Cover the passing lane behind you", "Recover together when the press is broken"},
				[]string{"6v3"}, []string{"6v5"}, kit("mini goal", 2, "bib", 10, "cone", 12, "football", 10)},
			{"Game with a pressing bonus", "Apply the triggers in a match picture", "Full or three-quarter pitch in the team's match format", 35,
				[]string{"A goal within ten seconds of winning the ball in the middle third counts double"},
				[]string{"Trigger words: 'press' and 'hold'", "Stay compact vertically and horizontally"},
				[]string{"Attackers get an extra player"}, []string{"Remove the time limit"}, kit("bib", 20, "full-size goal", 2, "football", 12)},
			reflection("Ask the midfield which trigger they saw most often."),
		},
		metrics: []string{"More regains in the middle third than last week", "Distance between the lines stays under 15 m"},
	},
	{
		key: "counterpress", title: "Counter-press in five seconds after losing the ball", titleID: "Pressing balik lima detik setelah kehilangan bola", minAge: 12, load: "HIGH",
		objective: "React at once after losing the ball: win it back or stop the counter-attack",
		why:       "Most goals against us follow a turnover in midfield; an immediate reaction stops the counter-attack.",
		drills: []drill{
			{"Rondo with a transition to press", "Switch from possession to pressing instantly", "15x15 m square, 5v2; the pair that loses the ball presses for five seconds", 15,
				[]string{"Regain inside five seconds scores a point"}, []string{"Nearest player presses at once", "Others close the passing lanes"},
				[]string{"Four seconds"}, []string{"Six seconds"}, kit("cone", 8, "bib", 4, "football", 6)},
			{"4v4 plus two with a five-second rule", "Win the ball back within five seconds of losing it", "30x30 m area, two neutral players", 30,
				[]string{"A team that regains within five seconds scores a point", "Neutrals play with the team in possession"},
				[]string{"Sprint to the ball, not to your position", "Press as a group of three around the ball", "If the press is beaten, delay and recover"},
				[]string{"Remove the neutrals"}, []string{"Add a third neutral"}, kit("bib", 10, "cone", 12, "football", 8)},
			{"Game: regains in five seconds win a bonus point", "Counter-press in the full game", "Two-thirds of a pitch, equal teams with goalkeepers", 40,
				[]string{"A regain within five seconds of losing the ball earns a bonus point"}, []string{"Rest defence: two players stay behind the ball", "Recover into the block after five seconds"},
				[]string{"Bonus only for regains in the attacking half"}, []string{"Seven seconds to regain"}, kit("bib", 16, "full-size goal", 2, "football", 10)},
			reflection("Ask who reacted first after a loss and why."),
		},
		metrics: []string{"More regains within five seconds of a loss", "Fewer counter-attacks reaching our box"},
	},
	{
		key: "transition", title: "Attacking transition: fast break after winning the ball", titleID: "Transisi menyerang: serangan balik cepat", minAge: 12, load: "HIGH",
		objective: "Attack quickly and directly in the first seconds after regaining possession",
		why:       "Opponents are most open straight after they lose the ball; quick forward play turns regains into chances.",
		drills: []drill{
			{"Wave counter-attacks 3v2", "Attack at speed with numbers", "Half pitch, three attackers break against two recovering defenders", 20,
				[]string{"Shoot within eight seconds", "The next wave starts as soon as the attack ends"}, []string{"First pass forward if possible", "Runners wide and in behind", "Carry the ball at speed into space"},
				[]string{"Add a third defender"}, []string{"3v1"}, kit("full-size goal", 1, "bib", 6, "cone", 8, "football", 12)},
			{"5v5 transition game with counter goals", "Switch from defending to attacking instantly", "40x30 m area with a big goal and two counter goals at each end", 35,
				[]string{"After a regain, score in a counter goal within six seconds for two points"},
				[]string{"Look forward first after winning the ball", "Support the ball carrier with forward runs"},
				[]string{"Four seconds"}, []string{"Eight seconds"}, kit("mini goal", 4, "full-size goal", 2, "bib", 10, "football", 10)},
			{"Game with a shot clock after regains", "Apply fast breaks in a match picture", "Three-quarter pitch in the team's match format", 30,
				[]string{"After a regain the team has eight seconds to shoot for a bonus point"}, []string{"Decide early: counter or keep the ball", "Protect the counter with rest defence"},
				[]string{"Six-second shot clock"}, []string{"Ten-second shot clock"}, kit("bib", 20, "full-size goal", 2, "football", 12)},
			reflection("Ask players when they chose to counter and when to keep the ball."),
		},
		metrics: []string{"More shots within ten seconds of a regain", "First pass after a regain goes forward more often"},
	},
	{
		key: "setpieces", title: "Set pieces: corners and free kicks", titleID: "Situasi bola mati: tendangan sudut dan tendangan bebas", minAge: 12, load: "LOW",
		objective: "Rehearse attacking and defending set pieces with clear roles",
		why:       "Set pieces decide close matches; clear roles can be rehearsed at low intensity before match day.",
		drills: []drill{
			{"Delivery practice", "Consistent delivery into target zones", "Corners and wide free kicks with target zones marked by flat markers", 20,
				[]string{"Each taker delivers five balls per zone"}, []string{"Approach at an angle", "Strike through the ball for whip"},
				[]string{"Add a goalkeeper"}, []string{"Shorter distance"}, kit("flat marker", 12, "full-size goal", 1, "football", 16)},
			{"Attacking corners: two routines", "Rehearse near-post flick and back-post runs", "Penalty area, attackers against passive defenders", 25,
				[]string{"Walk-through, then at match speed"}, []string{"Timing of the runs matters more than speed", "Block the marker legally for the runner"},
				[]string{"Active defenders"}, []string{"Unopposed"}, kit("full-size goal", 1, "bib", 10, "football", 12)},
			{"Defending corners: zones plus markers", "Organise the defensive set-up", "Penalty area, zonal players at the near post and six-yard box plus markers", 25,
				[]string{"Every attacker is picked up before the kick"}, []string{"Attack the ball at its highest point", "Clear high, wide and far"},
				[]string{"Add a short-corner option for the attackers"}, []string{"Fewer attackers"}, kit("full-size goal", 1, "bib", 10, "football", 12)},
			{"Short game with restarts", "Use the routines in a game", "Half pitch game where every out-of-play ball becomes a set piece", 20,
				[]string{"Corners every time the ball goes behind"}, []string{"Call the routine name before the kick"},
				[]string{"Free kicks for every foul"}, []string{"Coach restarts play"}, kit("bib", 16, "full-size goal", 2, "football", 10)},
		},
		metrics: []string{"Every player can name their set-piece role", "Deliveries reach the target zone most of the time"},
	},
	{
		key: "matchprep", title: "Match preparation: shape, restarts and a short game", titleID: "Persiapan pertandingan", minAge: 10, load: "LOW",
		objective: "Rehearse team shape and restarts at low intensity the day before the match",
		why:       "The match is close, so the session keeps the load low while confirming roles.",
		drills: []drill{
			{"Activation and passing rhythm", "Prepare the body without fatigue", "Passing pattern in groups of five", 15,
				[]string{"Two touches"}, []string{"Crisp passes, sharp movements", "Short bursts, long rests"},
				[]string{"One touch"}, []string{"Unlimited touches"}, kit("cone", 8, "football", 8)},
			{"Team shape walk-through", "Confirm positions in and out of possession", "Half pitch, starting line-up against shadow opponents", 20,
				[]string{"Coach moves the ball, players shift"}, []string{"Distances between lines", "Who presses first on a goal kick"},
				[]string{"Passive opponents"}, []string{"Walk only"}, kit("cone", 12, "bib", 11, "football", 4)},
			{"Restarts: goal kicks, throw-ins and kick-offs", "Rehearse the first actions of each restart", "Half pitch with set positions for each restart", 20,
				[]string{"Each restart three times"}, []string{"Clear signals from the taker", "Everyone knows their first movement"},
				[]string{"Add opponents"}, []string{"Walk-through"}, kit("full-size goal", 1, "bib", 11, "football", 6)},
			{"Short game at low intensity", "Finish with a game without heavy duels", "Half pitch, two periods of eight minutes", 25,
				[]string{"No slide tackles", "Two touches"}, []string{"Play with your match-day roles"},
				[]string{"One touch"}, []string{"Free play"}, kit("bib", 16, "full-size goal", 2, "football", 6)},
			reflection("Confirm roles and the plan for the match."),
		},
		metrics: []string{"Players leave fresh (RPE 4 or lower)", "Everyone knows their restart role"},
	},
	{
		key: "goalkeeper", title: "Goalkeeper distribution and building out", titleID: "Distribusi penjaga gawang dan membangun serangan", minAge: 12, load: "MEDIUM",
		objective: "Goalkeepers start attacks with accurate distribution under pressure",
		why:       "Our build-up begins with the goalkeeper; distribution under pressure needs regular team practice.",
		drills: []drill{
			{"Goalkeeper handling and footwork", "Prepare the goalkeepers while outfield players pass", "Goalkeepers with the coach in the penalty area; outfield passing pattern alongside", 15,
				[]string{"Catch, set and distribute every ball"}, []string{"Set position before the shot", "Soft hands, body behind the ball"},
				[]string{"Add a deflection pole"}, []string{"Rolled balls"}, kit("pole", 2, "cone", 8, "football", 14)},
			{"Distribution to the free player", "Choose the right pass from the goalkeeper", "Defensive half, four receivers and two pressers; the coach calls a colour", 25,
				[]string{"Goalkeeper plays to the free receiver within three seconds"}, []string{"Scan before receiving the back pass", "Pass to the far foot, away from pressure", "Throw when it is quicker than kicking"},
				[]string{"Three pressers"}, []string{"One presser"}, kit("bib", 8, "cone", 12, "football", 12)},
			{"7v6 build-up from the goalkeeper", "Use the goalkeeper as an extra player", "Two-thirds of a pitch, goalkeeper plus six against six pressers", 35,
				[]string{"Attackers score by reaching the halfway line with the ball under control"}, []string{"Goalkeeper steps up to support the centre-backs", "Play around the press or over it"},
				[]string{"Pressers may press the goalkeeper"}, []string{"7v5"}, kit("bib", 14, "cone", 12, "full-size goal", 1, "football", 12)},
			reflection("Ask the goalkeepers which option they saw first."),
		},
		metrics: []string{"Goalkeeper distribution finds a teammate most of the time", "Fewer long balls under no pressure"},
	},
	{
		key: "speed", title: "Speed and agility with the ball", titleID: "Kecepatan dan kelincahan dengan bola", minAge: 14, load: "HIGH",
		objective: "Improve acceleration, deceleration and change of direction in football actions",
		why:       "Match analysis shows we lose races to loose balls; short, maximal efforts with full rest build speed.",
		drills: []drill{
			{"Dynamic warm-up and mobility", "Prepare muscles and joints for maximal efforts", "Two lines of flat markers 20 m apart", 15,
				[]string{"Progress from jogging to 80% runs"}, []string{"Tall posture, relaxed shoulders", "Land softly when changing direction"},
				[]string{"Add skipping patterns"}, []string{"Shorter distance"}, kit("flat marker", 12)},
			{"Agility ladder and change-of-direction runs", "Quick feet and sharp cuts", "Three stations: agility ladder, mini hurdles and a cone slalom", 20,
				[]string{"Full recovery between repetitions"}, []string{"Short steps before the cut", "Push off the outside foot"},
				[]string{"Finish each station with a ball"}, []string{"Walk-through"}, kit("agility ladder", 3, "mini hurdle", 12, "cone", 20)},
			{"Reaction sprints to a finish", "React and accelerate from different starts", "Pairs race 10-15 m on a visual cue, the winner finishes on goal", 25,
				[]string{"Rest 60 seconds between races"}, []string{"First three steps explosive", "Low body angle at the start"},
				[]string{"Start from lying down"}, []string{"Shorter race"}, kit("cone", 10, "full-size goal", 1, "football", 10)},
			{"4v4 with maximum effort bouts", "Transfer speed into the game", "30x20 m pitch with two goals", 25,
				[]string{"Four bouts of three minutes with full recovery"}, []string{"Win the race to every loose ball"},
				[]string{"Two-minute bouts"}, []string{"Longer rest"}, kit("full-size goal", 2, "bib", 8, "football", 8)},
			reflection("Ask players to rate their effort in the final bout."),
		},
		metrics: []string{"Every player completes the sprint block at high quality", "Session RPE between 7 and 8"},
	},
	{
		key: "coordination", title: "Coordination and agility games", titleID: "Koordinasi dan kelincahan", minAge: 8, maxAge: 12, load: "MEDIUM",
		objective: "Develop balance, coordination and agility through playful movement games",
		why:       "Young players develop athletic skills best through play, which supports every football action.",
		drills: []drill{
			{"Animal movements and tag games", "Warm up with playful movement", "20x20 m area", 15,
				[]string{"Change the animal on the coach's call"}, []string{"Balance on landing", "Use arms for balance"},
				[]string{"Add a ball per player"}, []string{"Smaller area"}, kit("cone", 8)},
			{"Coordination stations", "Balance, rhythm and quick feet", "Four stations: ladder, hurdles, balance line and catching", 25,
				[]string{"Two minutes per station"}, []string{"Quality before speed", "Look ahead, not at the feet"},
				[]string{"Add a ball at each station"}, []string{"Slower tempo"}, kit("agility ladder", 2, "mini hurdle", 8, "cone", 12, "football", 6)},
			{"Dribble relay races", "Combine speed with ball control", "Relay lanes of 15 m with cones to slalom", 20,
				[]string{"The ball must pass every cone"}, []string{"Small touches around the cones", "Head up on the straight"},
				[]string{"Weaker foot only"}, []string{"Fewer cones"}, kit("cone", 20, "football", 8)},
			{"Small-sided game 4v4", "Enjoy a free game", "25x20 m pitch with mini goals", 25,
				[]string{"Everyone must touch the ball before a goal counts"}, []string{"Encourage dribbling"},
				[]string{"Two touches"}, []string{"Bigger goals"}, kit("mini goal", 4, "bib", 8, "football", 4)},
			reflection("Ask which station was the hardest."),
		},
		metrics: []string{"Every child active for most of the session", "Better balance at the stations than last month"},
	},
	{
		key: "recovery", title: "Recovery session: mobility, stretching and light play", titleID: "Pemulihan: mobilitas dan peregangan", minAge: 14, load: "RECOVERY",
		objective: "Recover after the match with light activity, mobility and reflection",
		why:       "Two days after a match the starters need to recover while the squad keeps moving.",
		drills: []drill{
			{"Easy jog and mobility", "Increase blood flow without load", "Around the pitch and a mobility circuit", 20,
				[]string{"Conversational pace"}, []string{"Full range of movement in hips and ankles"},
				[]string{"Add light skipping"}, []string{"Walk"}, kit("flat marker", 10)},
			{"Light technical play", "Keep touches without intensity", "Pairs and small groups passing in a large area", 20,
				[]string{"No duels"}, []string{"Relaxed, accurate passing"},
				[]string{"One touch"}, []string{"Unlimited touches"}, kit("cone", 8, "football", 10)},
			{"Match review in small groups", "Reflect on the last match", "Walk-and-talk groups of four with a staff member", 20,
				[]string{"Each group names one strength and one improvement"}, []string{"Use examples from the match"},
				[]string{"Groups present to the team"}, []string{"Coach leads the discussion"}, kit()},
			{"Stretching and cool-down", "Finish relaxed", "Group circle", 20,
				[]string{"Hold each stretch 30 seconds"}, []string{"Breathe out into each stretch"},
				[]string{"Partner stretches"}, []string{"Shorter holds"}, kit()},
		},
		metrics: []string{"Session RPE 3 or lower", "Every player completes the review task"},
	},
	{
		key: "ballmastery", title: "Ball mastery and first touch", titleID: "Teknik dasar dan sentuhan pertama", minAge: 8, maxAge: 12, load: "LOW",
		objective: "Develop close control and a clean first touch with both feet",
		why:       "Young players need thousands of touches; a clean first touch is the base of every later skill.",
		drills: []drill{
			{"Ball mastery moves", "Many touches with both feet", "One ball per player in a 20x20 m square", 20,
				[]string{"New move every minute"}, []string{"Soft touches, ball close", "Use the sole, inside and outside"},
				[]string{"Moves at speed"}, []string{"Slower tempo"}, kit("cone", 8, "football", 16)},
			{"First touch into space", "Move the ball away from a cone defender", "Pairs 10 m apart with a cone as a defender beside each receiver", 25,
				[]string{"First touch must go past the cone"}, []string{"Open the body before the ball arrives", "Touch into the space you want to play in"},
				[]string{"Replace the cone with a passive defender"}, []string{"Closer distance"}, kit("cone", 16, "football", 10)},
			{"Rebounder and wall passes", "Receive balls from different heights", "Rebounders and a wall, small groups", 20,
				[]string{"Control and pass back in two touches"}, []string{"Cushion the ball", "Keep the ankle relaxed"},
				[]string{"One touch"}, []string{"Catch and pass"}, kit("rebounder", 2, "football", 8)},
			{"3v3 game", "Use the first touch in a game", "20x15 m pitch with mini goals", 25,
				[]string{"A goal after a good first touch counts double"}, []string{"Praise clean first touches"},
				[]string{"Two touches"}, []string{"Free play"}, kit("mini goal", 4, "bib", 6, "football", 4)},
			reflection("Ask which surface of the foot felt easiest today."),
		},
		metrics: []string{"More first touches into space than last week", "Every player uses both feet"},
	},
	{
		key: "festival", title: "Small-sided games festival (3v3 and 4v4)", titleID: "Festival permainan kecil 3 lawan 3", minAge: 8, maxAge: 10, load: "MEDIUM",
		objective: "Maximise touches and decisions in small-sided games",
		why:       "Small-sided games give every child many touches and decisions, which is how young players learn the game.",
		drills: []drill{
			{"Tag with a ball", "Warm up playfully", "20x20 m area, every player with a ball", 10,
				[]string{"Taggers dribble too"}, []string{"Keep the ball close while dodging"},
				[]string{"More taggers"}, []string{"Taggers without a ball"}, kit("cone", 8, "football", 12)},
			{"3v3 to six mini goals", "Find the free goal", "Two 25x20 m pitches, three mini goals at each end", 35,
				[]string{"Score in any of the three goals", "Kick-ins instead of throw-ins"}, []string{"Look up to find the free goal", "Dribble when there is space, pass when there is not"},
				[]string{"Two touches"}, []string{"Bigger pitch"}, kit("mini goal", 6, "bib", 6, "cone", 16, "football", 6)},
			{"4v4 festival rotation", "Play against different opponents", "Four pitches, teams rotate every five minutes", 40,
				[]string{"Winners move up one pitch"}, []string{"Everyone plays in goal once"},
				[]string{"Add a joker player"}, []string{"Shorter games"}, kit("mini goal", 4, "bib", 8, "cone", 16, "football", 6)},
			reflection("Ask each child for their favourite moment."),
		},
		metrics: []string{"Every child scores or assists at least once", "Few players standing still"},
	},
	{
		key: "conditioning", title: "Game-based conditioning: repeated sprints", titleID: "Kondisi fisik lewat permainan", minAge: 14, load: "HIGH",
		objective: "Build repeated-sprint ability through high-intensity small-sided games",
		why:       "Players fade in the last twenty minutes of matches; game-based conditioning keeps the ball involved.",
		drills: []drill{
			{"Dynamic warm-up", "Prepare for high intensity", "Lines of flat markers 25 m apart", 15,
				[]string{"Build to three 80% strides"}, []string{"Relaxed arm action", "Decelerate over three steps"},
				[]string{"Add accelerations"}, []string{"Fewer strides"}, kit("flat marker", 12)},
			{"2v2 duels to goal", "Short, intense duels", "20x15 m pitches with mini goals", 20,
				[]string{"30 seconds on, 90 seconds off"}, []string{"Win the first duel", "Recover immediately after losing the ball"},
				[]string{"20 seconds off"}, []string{"Longer rest"}, kit("mini goal", 4, "bib", 8, "football", 10)},
			{"4v4 high-intensity games", "Sustain intensity over repeated bouts", "30x25 m pitch with goalkeepers", 30,
				[]string{"Four bouts of four minutes, two minutes rest", "Balls ready around the pitch for quick restarts"},
				[]string{"Sprint to support the ball", "Press as soon as the ball is lost"},
				[]string{"Three-minute rest reduced to ninety seconds"}, []string{"Shorter bouts"}, kit("full-size goal", 2, "bib", 8, "football", 12)},
			{"Recovery run and stretching", "Bring the heart rate down", "Easy jog around the pitch, then static stretches", 15,
				[]string{"Conversational pace"}, []string{"Rehydrate during the stretches"},
				[]string{"Longer jog"}, []string{"Walk"}, kit()},
		},
		metrics: []string{"Work rate stays high in the last bout", "Session RPE between 7 and 8"},
	},
}

func template(key string) *sessionTemplate {
	for index := range sessionLibrary {
		if sessionLibrary[index].key == key {
			return &sessionLibrary[index]
		}
	}
	panic("unknown session template " + key)
}

// minutes splits a session over its drills by weight, in five-minute steps, keeping the exact total.
func minutes(total int, drills []drill) []int {
	weights := 0
	for _, d := range drills {
		weights += d.weight
	}
	out := make([]int, len(drills))
	sum, largest := 0, 0
	for index, d := range drills {
		exact := float64(total*d.weight) / float64(weights)
		out[index] = max(5, int(exact/5+0.5)*5)
		sum += out[index]
		if out[index] > out[largest] {
			largest = index
		}
	}
	out[largest] += total - sum
	return out
}

// build turns a template into a plan that passes the same validation as a coach's plan.
func (t *sessionTemplate) build(title string, duration, players int, why string) (training.Plan, []byte, error) {
	durations := minutes(duration, t.drills)
	activities := make([]training.Activity, len(t.drills))
	needed := map[string]int{}
	order := []string{}
	for index, d := range t.drills {
		for _, item := range d.kit {
			key := strings.ToLower(item.Name)
			if _, seen := needed[key]; !seen {
				order = append(order, key)
			}
			needed[key] = max(needed[key], item.Quantity)
		}
		activities[index] = training.Activity{Title: d.title, DurationMinutes: durations[index], Objective: d.objective, Setup: d.setup,
			Rules: d.rules, CoachingPoints: d.points, Progressions: d.progressions, Regressions: d.regressions, Equipment: d.kit}
	}
	equipment := make([]training.Equipment, 0, len(order))
	for _, name := range order {
		equipment = append(equipment, training.Equipment{Name: name, Quantity: needed[name]})
	}
	plan := training.Plan{Title: title, PrimaryObjective: t.objective, DurationMinutes: duration, TrainingLoad: t.load,
		PlayerCount: max(1, players), WhyThisSession: why, Activities: activities, Equipment: equipment,
		SuccessMetrics: t.metrics, SourceIDs: []string{}}
	raw, err := json.Marshal(plan)
	if err != nil {
		return plan, nil, err
	}
	if err := training.ValidatePlan(raw); err != nil {
		return plan, nil, fmt.Errorf("session template %q does not pass plan validation: %w", t.key, err)
	}
	return plan, raw, nil
}
