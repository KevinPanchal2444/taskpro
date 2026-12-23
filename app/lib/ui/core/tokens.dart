// Made by tokens.mjs from tokens.json. Do not edit.
import 'package:flutter/painting.dart' show BoxShadow, Color, Offset;
import 'package:flutter/animation.dart' show Cubic;

class Colours {
  const Colours._({
    required this.ground,
    required this.sheet,
    required this.raised,
    required this.spine,
    required this.onSpine,
    required this.spineMuted,
    required this.spineHere,
    required this.ink,
    required this.textMuted,
    required this.line,
    required this.lineStrong,
    required this.action,
    required this.actionHover,
    required this.onAction,
    required this.link,
    required this.marker,
    required this.onMarker,
    required this.selected,
    required this.hover,
    required this.danger,
    required this.onDanger,
    required this.good,
    required this.focus,
    required this.float,
    required this.veil,
    required this.lock,
    required this.onLock,
    required this.swatchGray,
    required this.swatchBlue,
    required this.swatchCyan,
    required this.swatchGreen,
    required this.swatchAmber,
    required this.swatchRed,
    required this.swatchPink,
    required this.swatchViolet,
  });

  final Color ground;
  final Color sheet;
  final Color raised;
  final Color spine;
  final Color onSpine;
  final Color spineMuted;
  final Color spineHere;
  final Color ink;
  final Color textMuted;
  final Color line;
  final Color lineStrong;
  final Color action;
  final Color actionHover;
  final Color onAction;
  final Color link;
  final Color marker;
  final Color onMarker;
  final Color selected;
  final Color hover;
  final Color danger;
  final Color onDanger;
  final Color good;
  final Color focus;
  final Color float;
  final Color veil;
  final Color lock;
  final Color onLock;
  final Color swatchGray;
  final Color swatchBlue;
  final Color swatchCyan;
  final Color swatchGreen;
  final Color swatchAmber;
  final Color swatchRed;
  final Color swatchPink;
  final Color swatchViolet;

  static const light = Colours._(
    ground: Color(0xFFEBF0F0),
    sheet: Color(0xFFFFFFFF),
    raised: Color(0xFFFFFFFF),
    spine: Color(0xFFEBF0F0),
    onSpine: Color(0xFF1D3438),
    spineMuted: Color(0xFF50656A),
    spineHere: Color(0xFFFFFFFF),
    ink: Color(0xFF0F2226),
    textMuted: Color(0xFF52676B),
    line: Color(0xFFDDE5E5),
    lineStrong: Color(0xFF71878B),
    action: Color(0xFF0B5A64),
    actionHover: Color(0xFF084750),
    onAction: Color(0xFFFFFFFF),
    link: Color(0xFF0B5C69),
    marker: Color(0xFFFFDB4D),
    onMarker: Color(0xFF10272B),
    selected: Color(0xFFDDEEED),
    hover: Color(0xFFF2F6F6),
    danger: Color(0xFFB3261E),
    onDanger: Color(0xFFFFFFFF),
    good: Color(0xFF1C744A),
    focus: Color(0xFF0B7180),
    float: Color(0xFFFFFFFF),
    veil: Color(0xFF040E11),
    lock: Color(0xFF26444B),
    onLock: Color(0xFFFFFFFF),
    swatchGray: Color(0xFF647377),
    swatchBlue: Color(0xFF2F6FC4),
    swatchCyan: Color(0xFF0F7F94),
    swatchGreen: Color(0xFF2C8150),
    swatchAmber: Color(0xFFA86400),
    swatchRed: Color(0xFFC23B31),
    swatchPink: Color(0xFFBB3F80),
    swatchViolet: Color(0xFF7653C0),
  );

  static const dark = Colours._(
    ground: Color(0xFF0C1112),
    sheet: Color(0xFF151B1C),
    raised: Color(0xFF1F2829),
    spine: Color(0xFF0C1112),
    onSpine: Color(0xFFD9E4E4),
    spineMuted: Color(0xFF93A7A9),
    spineHere: Color(0xFF1F2829),
    ink: Color(0xFFE8EFEF),
    textMuted: Color(0xFFA0B3B5),
    line: Color(0xFF273233),
    lineStrong: Color(0xFF718789),
    action: Color(0xFF7FD1D9),
    actionHover: Color(0xFFA6E3E8),
    onAction: Color(0xFF05262B),
    link: Color(0xFF8AD5DD),
    marker: Color(0xFFFFD84A),
    onMarker: Color(0xFF1F1A02),
    selected: Color(0xFF1C3437),
    hover: Color(0xFF1C2425),
    danger: Color(0xFFFF9D94),
    onDanger: Color(0xFF3A0905),
    good: Color(0xFF6FCB9A),
    focus: Color(0xFFA6E3E8),
    float: Color(0xFF232D2F),
    veil: Color(0xFF040E11),
    lock: Color(0xFF26444B),
    onLock: Color(0xFFFFFFFF),
    swatchGray: Color(0xFFA4B3B5),
    swatchBlue: Color(0xFF7FB2F2),
    swatchCyan: Color(0xFF5CC4D8),
    swatchGreen: Color(0xFF6CC791),
    swatchAmber: Color(0xFFE5A94A),
    swatchRed: Color(0xFFF58C83),
    swatchPink: Color(0xFFF08FBD),
    swatchViolet: Color(0xFFB79BEF),
  );
}

abstract final class Sizes {
  static const double textSmall = 13;
  static const double text = 14;
  static const double textReading = 16;
  static const double textHeading = 21;
  static const double textPage = 28;
  static const double lineSmall = 18;
  static const double lineText = 20;
  static const double lineReading = 25;
  static const double lineHeading = 27;
  static const double linePage = 34;
  static const double space1 = 4;
  static const double space2 = 8;
  static const double space3 = 12;
  static const double space4 = 16;
  static const double space6 = 24;
  static const double space8 = 32;
  static const double space12 = 48;
  static const double cornerBox = 5;
  static const double cornerControl = 8;
  static const double cornerCard = 10;
  static const double cornerFloat = 12;
  static const double cornerSheet = 14;
  static const double cornerDialog = 18;
  static const double marginColumn = 104;
  static const double spineWidth = 232;
  static const double taskWidth = 468;
  static const double readingWidth = 680;
  static const double controlList = 32;
  static const double controlForm = 40;
  static const double controlTouch = 48;
}

abstract final class Times {
  static const press = Duration(milliseconds: 120);
  static const quick = Duration(milliseconds: 160);
  static const move = Duration(milliseconds: 240);
  static const panel = Duration(milliseconds: 340);
  static const reveal = Duration(milliseconds: 480);
}

abstract final class Moves {
  static const arrive = Cubic(0.22, 1, 0.36, 1);
  static const travel = Cubic(0.65, 0, 0.35, 1);
  static const panel = Cubic(0.32, 0.72, 0, 1);
}

abstract final class Fonts {
  static const sans = 'TikTok Sans';
}

abstract final class Shadows {
  static const lightCard = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x12082025)),
    BoxShadow(offset: Offset(0, 1), blurRadius: 2, spreadRadius: 0, color: Color(0x14082025)),
  ];
  static const lightLift = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x0F082025)),
    BoxShadow(offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2, color: Color(0x1F082025)),
  ];
  static const lightFloat = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x14082025)),
    BoxShadow(offset: Offset(0, 12), blurRadius: 32, spreadRadius: -6, color: Color(0x33082025)),
  ];
  static const lightHeld = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x0F082025)),
    BoxShadow(offset: Offset(0, 18), blurRadius: 36, spreadRadius: -8, color: Color(0x47082025)),
  ];
  static const darkCard = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x00000000)),
    BoxShadow(offset: Offset(0, 1), blurRadius: 2, spreadRadius: 0, color: Color(0x66000000)),
  ];
  static const darkLift = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x00000000)),
    BoxShadow(offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2, color: Color(0x80000000)),
  ];
  static const darkFloat = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x99000000)),
    BoxShadow(offset: Offset(0, 12), blurRadius: 32, spreadRadius: -6, color: Color(0xA6000000)),
  ];
  static const darkHeld = [
    BoxShadow(offset: Offset(0, 0), blurRadius: 0, spreadRadius: 1, color: Color(0x80000000)),
    BoxShadow(offset: Offset(0, 18), blurRadius: 36, spreadRadius: -8, color: Color(0xBF000000)),
  ];
}
